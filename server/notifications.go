package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
)

const (
	severityInfo     = "info"
	severityWarn     = "warn"
	severityCritical = "critical"
)

// ruleKinds 是参与合并的四类高频改动，顺序即摘要里的展示顺序。
// 加目标与提额度同样会解锁更多可花金额，所以只按频次合并，不按方向筛。
var ruleKinds = []struct{ key, label string }{
	{"delete_goal", "删目标"},
	{"add_goal", "加目标"},
	{"quota", "改额度"},
	{"rename", "改名"},
}

type notificationView struct {
	ID         int64  `json:"id"`
	Type       string `json:"type"`
	Severity   string `json:"severity"`
	Body       string `json:"body"`
	ContractID int64  `json:"contractId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	Read       bool   `json:"read"`
}

type notificationsView struct {
	Items          []notificationView `json:"items"`
	UnreadCount    int                `json:"unreadCount"`
	CriticalUnread int                `json:"criticalUnread"`
}

// createNotification 通知是附属动作，失败只记日志，不影响主流程。
func createNotification(userID int64, kind, severity string, actorID, contractID int64, body string) {
	var cid any
	if contractID > 0 {
		cid = contractID
	}
	if _, err := db.Exec(
		`INSERT INTO notifications (user_id, type, severity, actor_id, contract_id, body)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		userID, kind, severity, actorID, cid, body,
	); err != nil {
		log.Printf("创建通知失败: %v", err)
	}
}

// handleListNotifications 未确认的 critical 置顶，其次按时间倒序。
func handleListNotifications(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	rows, err := db.Query(
		`SELECT id, type, severity, body, COALESCE(contract_id, 0),
		        CAST(UNIX_TIMESTAMP(created_at) AS SIGNED), (read_at IS NOT NULL)
		   FROM notifications
		  WHERE user_id = ?
		  ORDER BY (severity = 'critical' AND read_at IS NULL) DESC, id DESC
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
		if err := rows.Scan(
			&v.ID, &v.Type, &v.Severity, &v.Body, &v.ContractID, &v.CreatedAt, &read,
		); err != nil {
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

	var unread, critical int
	if err := db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(severity = 'critical'), 0)
		   FROM notifications WHERE user_id = ? AND read_at IS NULL`, me,
	).Scan(&unread, &critical); err != nil {
		writeError(w, http.StatusInternalServerError, "读取通知失败")
		return
	}
	writeJSON(w, http.StatusOK, notificationsView{
		Items: items, UnreadCount: unread, CriticalUnread: critical,
	})
}

// handleMarkNotificationsRead 批量已读跳过 critical：违约与逃逸动作必须逐条确认。
func handleMarkNotificationsRead(w http.ResponseWriter, r *http.Request) {
	if _, err := db.Exec(
		`UPDATE notifications SET read_at = UTC_TIMESTAMP()
		  WHERE user_id = ? AND read_at IS NULL AND severity <> ?`,
		currentUser(r), severityCritical,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "更新通知失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleReadNotification(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "通知 ID 无效")
		return
	}
	if _, err := db.Exec(
		`UPDATE notifications SET read_at = UTC_TIMESTAMP()
		  WHERE id = ? AND user_id = ? AND read_at IS NULL`,
		id, currentUser(r),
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

// notifySupervisors 把对账结果发给当前合约的所有好友监督者，判定非通过算 critical。
func notifySupervisors(contractID, actorID int64, actorAccount, title string, total int64, verdict string) {
	rows, err := db.Query("SELECT user_id FROM contract_shares WHERE contract_id = ?", contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	defer rows.Close()

	severity := severityInfo
	if verdict != "pass" {
		severity = severityCritical
	}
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
		createNotification(userID, "contract_settled", severity, actorID, contractID, body)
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

func actorText(account string) string {
	if account == "" {
		return "对方"
	}
	return account
}

// notifyRule 记录一次可反复发生的规则改动，并把同一天同一合约的改动合并进一条摘要。
// detail 只写改动本身（含可对照的数值），不加主语，主语由这里统一补。
func notifyRule(contractID, actorID int64, actorAccount, kind, detail string) {
	insertContractEvent(contractID, "rule_changed", "",
		fmt.Sprintf("%s %s", actorText(actorAccount), detail))

	rows, err := db.Query("SELECT user_id FROM contract_shares WHERE contract_id = ?", contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	defer rows.Close()

	groupKey := fmt.Sprintf("rule:%d:%s", contractID, todayDate().Format("2006-01-02"))
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			log.Printf("读取监督者失败: %v", err)
			return
		}
		if mergeRuleNotification(userID, actorAccount, kind, detail, groupKey) {
			continue
		}
		createRuleNotification(userID, actorID, contractID, actorAccount, kind, detail, groupKey)
	}
}

// createRuleNotification 摘要的第一条：带上聚合键，后续改动才能合并进来。
func createRuleNotification(userID, actorID, contractID int64, actorAccount, kind, detail, groupKey string) {
	body := fmt.Sprintf("%s %s", actorText(actorAccount), detail)
	if _, err := db.Exec(
		`INSERT INTO notifications
		        (user_id, type, severity, actor_id, contract_id, group_key, item_count, counts, last_detail, body)
		 VALUES (?, 'contract_rule_changed', ?, ?, ?, ?, 1, ?, ?, ?)`,
		userID, severityInfo, actorID, contractID, groupKey,
		encodeCounts(map[string]int{kind: 1}), detail, body,
	); err != nil {
		log.Printf("创建通知失败: %v", err)
	}
}

// mergeRuleNotification 命中当天的摘要行就合并并重新标未读；返回 false 表示需要新建。
func mergeRuleNotification(userID int64, actorAccount, kind, detail, groupKey string) bool {
	tx, err := db.Begin()
	if err != nil {
		log.Printf("合并通知失败: %v", err)
		return false
	}
	defer tx.Rollback()

	var id int64
	var raw string
	err = tx.QueryRow(
		`SELECT id, COALESCE(counts, '')
		   FROM notifications
		  WHERE user_id = ? AND group_key = ?
		  ORDER BY id DESC
		  LIMIT 1
		    FOR UPDATE`,
		userID, groupKey,
	).Scan(&id, &raw)
	if err == sql.ErrNoRows {
		return false
	}
	if err != nil {
		log.Printf("合并通知失败: %v", err)
		return false
	}

	counts := decodeCounts(raw)
	counts[kind]++
	total := 0
	for _, n := range counts {
		total += n
	}
	if _, err := tx.Exec(
		`UPDATE notifications
		    SET body = ?, counts = ?, last_detail = ?, item_count = ?, read_at = NULL
		  WHERE id = ?`,
		digestBody(actorAccount, counts, total, detail), encodeCounts(counts), detail, total, id,
	); err != nil {
		log.Printf("合并通知失败: %v", err)
		return false
	}
	if err := tx.Commit(); err != nil {
		log.Printf("合并通知失败: %v", err)
		return false
	}
	return true
}

// digestBody 先给分类计数看全貌，再给最近一次的可对照数字。
func digestBody(actorAccount string, counts map[string]int, total int, detail string) string {
	parts := make([]string, 0, len(ruleKinds))
	for _, k := range ruleKinds {
		if n := counts[k.key]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k.label, n))
		}
	}
	return fmt.Sprintf("%s 改了 %d 处：%s\n最近：%s",
		actorText(actorAccount), total, strings.Join(parts, " · "), detail)
}

func decodeCounts(raw string) map[string]int {
	counts := make(map[string]int)
	if raw == "" {
		return counts
	}
	if err := json.Unmarshal([]byte(raw), &counts); err != nil {
		return make(map[string]int)
	}
	return counts
}

func encodeCounts(counts map[string]int) string {
	b, err := json.Marshal(counts)
	if err != nil {
		return ""
	}
	return string(b)
}

// notifyRuleChange 推送不参与合并的规则变更，如监督者增减、开关严格模式。
func notifyRuleChange(contractID, actorID int64, actorAccount, contractTitle, detail, severity string) {
	body := fmt.Sprintf("%s 修改了合约「%s」：%s", actorText(actorAccount), contractTitle, detail)
	insertContractEvent(contractID, "rule_changed", "", body)
	notifyContractSupervisors(contractID, actorID, "contract_rule_changed", severity, body)
}

func notifyContractSupervisors(contractID, actorID int64, kind, severity, body string) {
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
		createNotification(userID, kind, severity, actorID, contractID, body)
	}
}
