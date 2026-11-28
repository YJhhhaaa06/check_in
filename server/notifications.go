package main

import (
	"fmt"
	"log"
	"net/http"
)

type notificationView struct {
	ID         int64  `json:"id"`
	Type       string `json:"type"`
	Body       string `json:"body"`
	ContractID int64  `json:"contractId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	Read       bool   `json:"read"`
}

type notificationsView struct {
	Items       []notificationView `json:"items"`
	UnreadCount int                `json:"unreadCount"`
}

// createNotification 通知是附属动作，失败只记日志，不影响主流程。
func createNotification(userID int64, kind string, actorID int64, contractID int64, body string) {
	var cid any
	if contractID > 0 {
		cid = contractID
	}
	if _, err := db.Exec(
		"INSERT INTO notifications (user_id, type, actor_id, contract_id, body) VALUES (?, ?, ?, ?, ?)",
		userID, kind, actorID, cid, body,
	); err != nil {
		log.Printf("创建通知失败: %v", err)
	}
}

func handleListNotifications(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	rows, err := db.Query(
		`SELECT id, type, body, COALESCE(contract_id, 0),
		        CAST(UNIX_TIMESTAMP(created_at) AS SIGNED), (read_at IS NOT NULL)
		   FROM notifications
		  WHERE user_id = ?
		  ORDER BY id DESC
		  LIMIT 50`, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取通知失败")
		return
	}
	defer rows.Close()

	items := make([]notificationView, 0)
	for rows.Next() {
		var v notificationView
		var read int
		if err := rows.Scan(&v.ID, &v.Type, &v.Body, &v.ContractID, &v.CreatedAt, &read); err != nil {
			writeError(w, http.StatusInternalServerError, "读取通知失败")
			return
		}
		v.Read = read == 1
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "读取通知失败")
		return
	}

	var unread int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM notifications WHERE user_id = ? AND read_at IS NULL", me,
	).Scan(&unread); err != nil {
		writeError(w, http.StatusInternalServerError, "读取通知失败")
		return
	}
	writeJSON(w, http.StatusOK, notificationsView{Items: items, UnreadCount: unread})
}

func handleMarkNotificationsRead(w http.ResponseWriter, r *http.Request) {
	if _, err := db.Exec(
		"UPDATE notifications SET read_at = UTC_TIMESTAMP() WHERE user_id = ? AND read_at IS NULL",
		currentUser(r),
	); err != nil {
		writeError(w, http.StatusInternalServerError, "更新通知失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func verdictText(verdict string) string {
	switch verdict {
	case "pass":
		return "通过"
	case "overspend":
		return "超支违约"
	case "low_completion":
		return "完成率违约"
	case "both":
		return "两项都违约"
	default:
		return verdict
	}
}

func moneyText(cents int64) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

// notifySupervisors 把对账结果发给当前合约的所有好友监督者。
func notifySupervisors(contractID, actorID int64, actorAccount, title string, total int64, verdict string) {
	rows, err := db.Query("SELECT user_id FROM contract_shares WHERE contract_id = ?", contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	defer rows.Close()

	body := fmt.Sprintf(
		"%s 的「%s」已对账：%s，支出 ¥%s",
		actorAccount, title, verdictText(verdict), moneyText(total),
	)
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			log.Printf("读取监督者失败: %v", err)
			return
		}
		createNotification(userID, "contract_settled", actorID, contractID, body)
	}
}

func insertContractEvent(contractID int64, eventType, dedupeKey, detail string) {
	var key any
	if dedupeKey != "" {
		key = dedupeKey
	}
	if _, err := db.Exec(
		"INSERT INTO contract_events (contract_id, type, dedupe_key, detail) VALUES (?, ?, ?, ?)",
		contractID, eventType, key, detail,
	); err != nil {
		log.Printf("写入合约事件失败: %v", err)
	}
}

func notifyRuleChange(contractID, actorID int64, actorAccount, contractTitle, detail string) {
	notifyRule(contractID, actorID, fmt.Sprintf(
		"%s 修改了合约「%s」：%s", actorText(actorAccount), contractTitle, detail,
	))
}

func actorText(account string) string {
	if account == "" {
		return "对方"
	}
	return account
}

// notifyRule 记录一次规则变更并推送监督者。文案由调用方给全，删目标这类事件要带上
// 「完成了几次、总额度缩水多少」这种可对照的数字，比形容词更有力。
func notifyRule(contractID, actorID int64, body string) {
	insertContractEvent(contractID, "rule_changed", "", body)
	notifyContractSupervisors(contractID, actorID, "contract_rule_changed", body)
}

func notifyContractSupervisors(contractID, actorID int64, kind, body string) {
	rows, err := db.Query("SELECT user_id FROM contract_shares WHERE contract_id = ?", contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			log.Printf("读取监督者失败: %v", err)
			return
		}
		createNotification(userID, kind, actorID, contractID, body)
	}
}
