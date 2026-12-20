package notify

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"checkin/internal/auth"
	"checkin/internal/platform"
	"checkin/internal/profile"
)

const (
	SeverityInfo     = "info"
	SeverityWarn     = "warn"
	SeverityCritical = "critical"
)

// systemPeerID 是「系统通知」这个会话的 actor_id。
const systemPeerID = 0

// ruleKinds 是参与每日汇总的规则改动，顺序即汇总里的展示顺序。
// 加目标与提额度同样会解锁更多可花金额，所以只按频次汇总，不按方向筛。
var ruleKinds = []struct{ key, label string }{
	{"delete_goal", "删目标"},
	{"add_goal", "加目标"},
	{"quota", "改额度"},
	{"rename", "改名"},
}

type messageView struct {
	ID            int64  `json:"id"`
	Type          string `json:"type"`
	Severity      string `json:"severity"`
	Body          string `json:"body"`
	ContractID    int64  `json:"contractId,omitempty"`
	PledgeVersion int    `json:"pledgeVersion,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	Read          bool   `json:"read"`
}

// messageDay 是同一天的消息，Summary 只统计当天的规则改动。
type messageDay struct {
	Day     string        `json:"day"`
	Summary string        `json:"summary,omitempty"`
	Items   []messageView `json:"items"`
}

type threadView struct {
	PeerID          int64  `json:"peerId"`
	PeerAccount     string `json:"peerAccount"`
	PeerName        string `json:"peerName"`
	Preview         string `json:"preview"`
	PreviewSeverity string `json:"previewSeverity"`
	PreviewAt       int64  `json:"previewAt"`
	Unread          int    `json:"unread"`
	CriticalUnread  int    `json:"criticalUnread"`
}

type threadsView struct {
	Threads        []threadView `json:"threads"`
	UnreadThreads  int          `json:"unreadThreads"`
	CriticalUnread int          `json:"criticalUnread"`
}

type threadDetailView struct {
	PeerID         int64        `json:"peerId"`
	PeerAccount    string       `json:"peerAccount"`
	PeerName       string       `json:"peerName"`
	CriticalUnread int          `json:"criticalUnread"`
	Days           []messageDay `json:"days"`
}

// createNotification 通知是附属动作，失败只记日志，不影响主流程。
func CreateNotification(userID int64, kind, severity string, actorID, contractID int64, body string) {
	InsertNotification(userID, kind, severity, actorID, contractID, "", body, 0)
}

// createNotificationWithPledge 在通知里附带某个版本的承诺资料图片。
func CreateNotificationWithPledge(userID int64, kind, severity string, actorID, contractID int64, body string, pledgeVersion int) {
	InsertNotification(userID, kind, severity, actorID, contractID, "", body, pledgeVersion)
}

func InsertNotification(userID int64, kind, severity string, actorID, contractID int64, ruleKind, body string, pledgeVersion int) {
	var cid any
	if contractID > 0 {
		cid = contractID
	}
	var rk any
	if ruleKind != "" {
		rk = ruleKind
	}
	var pv any
	if pledgeVersion > 0 {
		pv = pledgeVersion
	}
	if _, err := platform.DB.Exec(
		`INSERT INTO notifications
		        (user_id, type, severity, actor_id, contract_id, rule_kind, day, pledge_version, body)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		userID, kind, severity, actorID, cid, rk, platform.TodayDate().Format("2006-01-02"), pv, body,
	); err != nil {
		log.Printf("创建通知失败: %v", err)
	}
}

// handleListThreads 每个 actor 一个会话：长度取决于有往来的对象数，而不是事件数。
func HandleListThreads(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	rows, err := platform.DB.Query(
		`WITH ranked AS (
		     SELECT id, actor_id, body, severity, created_at,
		            CAST(SUM(CASE WHEN read_at IS NULL THEN 1 ELSE 0 END)
		                 OVER (PARTITION BY actor_id) AS SIGNED) AS unread,
		            CAST(SUM(CASE WHEN read_at IS NULL AND severity = 'critical' THEN 1 ELSE 0 END)
		                 OVER (PARTITION BY actor_id) AS SIGNED) AS critical_unread,
		            ROW_NUMBER() OVER (PARTITION BY actor_id ORDER BY id DESC) AS rn
		       FROM notifications
		      WHERE user_id = ?
		 )
		 SELECT r.actor_id, COALESCE(u.account, ''), `+profile.DisplayNameExpr+`,
		        r.body, r.severity, CAST(UNIX_TIMESTAMP(r.created_at) AS SIGNED),
		        r.unread, r.critical_unread
		   FROM ranked r
		   LEFT JOIN users u ON u.id = r.actor_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = r.actor_id
		  WHERE r.rn = 1
		  ORDER BY r.id DESC`, me, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}
	defer rows.Close()

	out := threadsView{Threads: make([]threadView, 0)}
	for rows.Next() {
		var t threadView
		if err := rows.Scan(
			&t.PeerID, &t.PeerAccount, &t.PeerName, &t.Preview,
			&t.PreviewSeverity, &t.PreviewAt, &t.Unread, &t.CriticalUnread,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
			return
		}
		if t.PeerID == systemPeerID {
			t.PeerName = "系统通知"
		}
		if t.Unread > 0 {
			out.UnreadThreads++
		}
		out.CriticalUnread += t.CriticalUnread
		out.Threads = append(out.Threads, t)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// handleGetThread 返回一个会话的消息，按自然日分组并附上当天的规则改动汇总。
func HandleGetThread(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	peerID, err := strconv.ParseInt(r.PathValue("peerId"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "会话 ID 无效")
		return
	}

	rows, err := platform.DB.Query(
		`SELECT id, type, severity, body, COALESCE(contract_id, 0), COALESCE(pledge_version, 0),
		        COALESCE(rule_kind, ''), day,
		        CAST(UNIX_TIMESTAMP(created_at) AS SIGNED), (read_at IS NOT NULL)
		   FROM notifications
		  WHERE user_id = ? AND actor_id = ?
		  ORDER BY id DESC
		  LIMIT 100`, me, peerID,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}
	defer rows.Close()

	type bucket struct {
		day    string
		counts map[string]int
		items  []messageView
	}
	buckets := make([]*bucket, 0)
	byDay := make(map[string]*bucket)
	critical := 0

	for rows.Next() {
		var m messageView
		var kind string
		var day time.Time
		var read int
		if err := rows.Scan(
			&m.ID, &m.Type, &m.Severity, &m.Body, &m.ContractID, &m.PledgeVersion,
			&kind, &day, &m.CreatedAt, &read,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
			return
		}
		m.Read = read == 1
		if m.Severity == SeverityCritical && !m.Read {
			critical++
		}

		key := day.Format("2006-01-02")
		b := byDay[key]
		if b == nil {
			b = &bucket{day: key, counts: make(map[string]int)}
			byDay[key] = b
			buckets = append(buckets, b)
		}
		if kind != "" {
			b.counts[kind]++
		}
		b.items = append(b.items, m)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}

	days := make([]messageDay, 0, len(buckets))
	for _, b := range buckets {
		days = append(days, messageDay{Day: b.day, Summary: daySummary(b.counts), Items: b.items})
	}

	out := threadDetailView{PeerID: peerID, CriticalUnread: critical, Days: days}
	if peerID == systemPeerID {
		out.PeerName = "系统通知"
	} else if err := platform.DB.QueryRow(
		`SELECT COALESCE(u.account, ''), `+profile.DisplayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.id = ?`, me, peerID,
	).Scan(&out.PeerAccount, &out.PeerName); err != nil {
		log.Printf("读取会话对象失败: %v", err)
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// handleReadThread 打开会话即把普通消息标为已读；critical 必须逐条确认。
func HandleReadThread(w http.ResponseWriter, r *http.Request) {
	peerID, err := strconv.ParseInt(r.PathValue("peerId"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "会话 ID 无效")
		return
	}
	if _, err := platform.DB.Exec(
		`UPDATE notifications SET read_at = UTC_TIMESTAMP()
		  WHERE user_id = ? AND actor_id = ? AND read_at IS NULL AND severity <> ?`,
		auth.CurrentUser(r), peerID, SeverityCritical,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "更新通知失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func HandleReadNotification(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "通知 ID 无效")
		return
	}
	if _, err := platform.DB.Exec(
		`UPDATE notifications SET read_at = UTC_TIMESTAMP()
		  WHERE id = ? AND user_id = ? AND read_at IS NULL`,
		id, auth.CurrentUser(r),
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "更新通知失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// daySummary 汇总当天这个合约被改了多少处，方便监督者在会话里一眼扫过。
func daySummary(counts map[string]int) string {
	total := 0
	for _, n := range counts {
		total += n
	}
	if total == 0 {
		return ""
	}
	parts := make([]string, 0, len(ruleKinds))
	for _, k := range ruleKinds {
		if n := counts[k.key]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", k.label, n))
		}
	}
	return fmt.Sprintf("改了 %d 处：%s", total, strings.Join(parts, " · "))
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

func MoneyText(cents int64) string {
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

// notifySupervisors 把对账结果发给当前合约的所有监督者（含有效互相监督伙伴），判定非通过算 critical。
func NotifySupervisors(contractID, actorID int64, actorAccount, title string, total int64, verdict string, pledgeVersion int) {
	recipients, err := ContractSupervisorRecipients(contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}

	severity := SeverityInfo
	if verdict != "pass" {
		severity = SeverityCritical
	}
	body := fmt.Sprintf(
		"%s 的「%s」已对账：%s，支出 ¥%s",
		actorAccount, title, verdictText(verdict), MoneyText(total),
	)
	for _, userID := range recipients {
		CreateNotificationWithPledge(userID, "contract_settled", severity, actorID, contractID, body, pledgeVersion)
	}
}

func InsertContractEvent(contractID int64, eventType, dedupeKey, detail string) {
	var key any
	if dedupeKey != "" {
		key = dedupeKey
	}
	if _, err := platform.DB.Exec(
		"INSERT INTO contract_events (contract_id, type, dedupe_key, detail) VALUES (?, ?, ?, ?)",
		contractID, eventType, key, detail,
	); err != nil {
		log.Printf("写入合约事件失败: %v", err)
	}
}

func ActorText(account string) string {
	if account == "" {
		return "对方"
	}
	return account
}

// notifyRule 记录一次规则改动并推送监督者。detail 只写改动本身与可对照的数值，
// 主语由这里补；rule_kind 用于会话里按天汇总。
func NotifyRule(contractID, actorID int64, actorAccount, kind, detail string) {
	body := fmt.Sprintf("%s %s", ActorText(actorAccount), detail)
	InsertContractEvent(contractID, "rule_changed", "", body)

	recipients, err := ContractSupervisorRecipients(contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	for _, userID := range recipients {
		InsertNotification(userID, "contract_rule_changed", SeverityInfo, actorID, contractID, kind, body, 0)
	}
}

// notifyRuleChange 推送不参与每日汇总的规则变更，如监督者增减、开关严格模式。
func NotifyRuleChange(contractID, actorID int64, actorAccount, contractTitle, detail, severity string, pledgeVersion int) {
	body := fmt.Sprintf("%s 修改了合约「%s」：%s", ActorText(actorAccount), contractTitle, detail)
	InsertContractEvent(contractID, "rule_changed", "", body)
	NotifyContractSupervisors(contractID, actorID, "contract_rule_changed", severity, body, pledgeVersion)
}

// notifySupervisorRemoved 在严格模式下把「移出监督者」推给被移除者本人与剩余监督者。
// 被移除者已经失去合约访问权，但这条通知附带的承诺资料仍按通知收件人鉴权。
func NotifySupervisorRemoved(contractID, actorID int64, actorAccount, title string, removedID int64, removedAccount string, pledgeVersion int) {
	body := fmt.Sprintf("%s 修改了合约「%s」：把 %s 移出监督者", ActorText(actorAccount), title, removedAccount)
	if pledgeVersion > 0 {
		body += "。附上合约所有者预先上传的承诺资料"
	}
	InsertContractEvent(contractID, "rule_changed", "", body)
	NotifyContractSupervisors(contractID, actorID, "contract_rule_changed", SeverityCritical, body, pledgeVersion)

	removedBody := fmt.Sprintf("%s 把你移出了合约「%s」的监督者，你不能再查看合约详情。", ActorText(actorAccount), title)
	if pledgeVersion > 0 {
		removedBody += "这条消息附带的承诺资料由合约所有者预先上传。"
	}
	CreateNotificationWithPledge(removedID, "contract_supervisor_removed", SeverityCritical, actorID, contractID, removedBody, pledgeVersion)
}

func NotifyContractSupervisors(contractID, actorID int64, kind, severity, body string, pledgeVersion int) {
	recipients, err := ContractSupervisorRecipients(contractID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	for _, userID := range recipients {
		CreateNotificationWithPledge(userID, kind, severity, actorID, contractID, body, pledgeVersion)
	}
}

// contractSupervisorRecipients 返回应收到严格模式/合约级通知的人：分享监督者 + 当前或今日仍有效的互相监督伙伴（去重）。
func ContractSupervisorRecipients(contractID int64) ([]int64, error) {
	today := platform.TodayDate().Format("2006-01-02")
	rows, err := platform.DB.Query(
		`SELECT user_id FROM contract_shares WHERE contract_id = ?
		 UNION
		 SELECT CASE WHEN contract_a_id = ? THEN user_b_id ELSE user_a_id END
		   FROM mutual_supervisions
		  WHERE (contract_a_id = ? OR contract_b_id = ?)
		    AND effective_from IS NOT NULL AND effective_from <= ?
		    AND (status = 'active'
		         OR (status = 'ended' AND effective_to IS NOT NULL AND effective_to >= ?))`,
		contractID, contractID, contractID, contractID, today, today,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
