package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// 互相监督关系状态。
const (
	mutualStatusPending   = "pending"
	mutualStatusActive    = "active"
	mutualStatusEnded     = "ended"
	mutualStatusDeclined  = "declined"
	mutualStatusCancelled = "cancelled"
)

// 打卡审批状态。
const (
	checkinApproved = "approved"
	checkinPending  = "pending"
	checkinRejected = "rejected"
	checkinExpired  = "expired"
)

// checkinApprovalExtraDays 是打卡日之后还能确认的天数：D、D+1、D+2 可确认。
const checkinApprovalExtraDays = 2

// 关系结束原因。
const (
	mutualReasonUnilateral    = "unilateral"
	mutualReasonUnfriend      = "unfriend"
	mutualReasonReplaced      = "replaced"
	mutualReasonDeclined      = "declined"
	mutualReasonCancelled     = "cancelled"
	mutualReasonContractEnded = "contract_ended"
	mutualReasonFailed        = "failed"
	mutualReasonAbandoned     = "abandoned"
	mutualReasonSettled       = "settled"
)

// mutualWindow 是某个互相监督关系覆盖的打卡日期区间（含首尾）。
type mutualWindow struct {
	From    time.Time
	To      time.Time
	ToValid bool
}

func (w mutualWindow) covers(d time.Time) bool {
	if d.Before(w.From) {
		return false
	}
	if w.ToValid && d.After(w.To) {
		return false
	}
	return true
}

// approvalLastDay 返回某个打卡日最晚可确认的日期（D+2）。
func approvalLastDay(checkinDate time.Time) time.Time {
	return checkinDate.AddDate(0, 0, checkinApprovalExtraDays)
}

// effectiveCheckinStatus 按当前日期推导有效状态：超过 D+2 仍未处理的 pending 视为 expired。
func effectiveCheckinStatus(status string, checkinDate, today time.Time) string {
	if status == checkinPending && today.After(approvalLastDay(checkinDate)) {
		return checkinExpired
	}
	return status
}

// canResubmitCheckin 只有打卡日当天、且被拒绝的打卡可以重新提交。
func canResubmitCheckin(status string, checkinDate, today time.Time) bool {
	return effectiveCheckinStatus(status, checkinDate, today) == checkinRejected && checkinDate.Equal(today)
}

// pendingCutoffDate 是仍可能有效的 pending 打卡的最早打卡日（today - 2）。
func pendingCutoffDate(today time.Time) time.Time {
	return today.AddDate(0, 0, -checkinApprovalExtraDays)
}

// ---------- 关系读取 ----------

type mutualRelation struct {
	ID            int64
	ContractAID   int64
	ContractBID   int64
	UserAID       int64
	UserBID       int64
	Status        string
	InvitedBy     int64
	EffectiveFrom sql.NullTime
	EffectiveTo   sql.NullTime
	CreatedAt     time.Time
	AcceptedAt    sql.NullTime
	EndedAt       sql.NullTime
	EndedBy       sql.NullInt64
	EndReason     string
}

const mutualSelect = `id, contract_a_id, contract_b_id, user_a_id, user_b_id, status, invited_by,
       effective_from, effective_to, created_at, accepted_at, ended_at, ended_by, end_reason`

func scanMutualRelation(row rowScanner) (*mutualRelation, error) {
	var r mutualRelation
	if err := row.Scan(
		&r.ID, &r.ContractAID, &r.ContractBID, &r.UserAID, &r.UserBID, &r.Status, &r.InvitedBy,
		&r.EffectiveFrom, &r.EffectiveTo, &r.CreatedAt, &r.AcceptedAt, &r.EndedAt, &r.EndedBy, &r.EndReason,
	); err != nil {
		return nil, err
	}
	return &r, nil
}

func (r *mutualRelation) contractForUser(userID int64) int64 {
	if r.UserAID == userID {
		return r.ContractAID
	}
	return r.ContractBID
}

func (r *mutualRelation) partnerUser(userID int64) int64 {
	if r.UserAID == userID {
		return r.UserBID
	}
	return r.UserAID
}

func (r *mutualRelation) partnerContract(contractID int64) int64 {
	if r.ContractAID == contractID {
		return r.ContractBID
	}
	return r.ContractAID
}

func (r *mutualRelation) window() mutualWindow {
	w := mutualWindow{ToValid: r.EffectiveTo.Valid}
	if r.EffectiveFrom.Valid {
		w.From = r.EffectiveFrom.Time
	}
	if r.EffectiveTo.Valid {
		w.To = r.EffectiveTo.Time
	}
	return w
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func loadMutualRelationByID(q rowQuerier, id int64, forUpdate bool) (*mutualRelation, error) {
	suffix := ""
	if forUpdate {
		suffix = " FOR UPDATE"
	}
	return scanMutualRelation(q.QueryRow(
		"SELECT "+mutualSelect+" FROM mutual_supervisions WHERE id = ?"+suffix, id,
	))
}

// findMutualCoveringDate 查找覆盖某个打卡日的互相监督关系；ended 但 effective_to 覆盖当天也算。
func findMutualCoveringDate(q rowQuerier, contractID int64, d time.Time) (*mutualRelation, error) {
	ds := d.Format("2006-01-02")
	return scanMutualRelation(q.QueryRow(
		`SELECT `+mutualSelect+`
		   FROM mutual_supervisions
		  WHERE (contract_a_id = ? OR contract_b_id = ?)
		    AND status IN ('active', 'ended')
		    AND effective_from IS NOT NULL AND effective_from <= ?
		    AND (effective_to IS NULL OR effective_to >= ?)
		  ORDER BY id DESC LIMIT 1`,
		contractID, contractID, ds, ds,
	))
}

// ---------- 合约信息与资格校验 ----------

type mutualContractInfo struct {
	ID          int64
	UserID      int64
	Account     string
	Title       string
	Status      string
	Strict      bool
	StartDate   time.Time
	PeriodDays  int
	AbandonedOn sql.NullTime
	FailedOn    sql.NullTime
}

const mutualContractSelect = `c.id, c.user_id, COALESCE(u.account, ''), c.title, c.status, c.strict,
       c.start_date, c.period_days, c.abandoned_on, c.failed_on`

func scanMutualContract(row rowScanner) (*mutualContractInfo, error) {
	var c mutualContractInfo
	var strict int
	if err := row.Scan(
		&c.ID, &c.UserID, &c.Account, &c.Title, &c.Status, &strict,
		&c.StartDate, &c.PeriodDays, &c.AbandonedOn, &c.FailedOn,
	); err != nil {
		return nil, err
	}
	c.Strict = strict == 1
	return &c, nil
}

func (c *mutualContractInfo) periodEnd() time.Time {
	return c.StartDate.AddDate(0, 0, c.PeriodDays-1)
}

// stillRunning 表示合约仍处于可审批的进行中状态（active 且未过周期结束日）。
func (c *mutualContractInfo) stillRunning(today time.Time) bool {
	return c.Status == "active" && !today.After(c.periodEnd())
}

// mutualActiveEnd 返回该合约不再需要互相监督审批的边界日期，以及是否已经不再处于“双活跃”状态。
// 边界日期当天仍按审批口径处理。
func (c *mutualContractInfo) mutualActiveEnd(today time.Time) (time.Time, bool) {
	switch c.Status {
	case "active":
		end := c.periodEnd()
		return end, today.After(end)
	case "abandoned":
		if c.AbandonedOn.Valid {
			return c.AbandonedOn.Time, true
		}
		return c.periodEnd(), true
	case "failed":
		if c.FailedOn.Valid {
			return c.FailedOn.Time, true
		}
		if c.AbandonedOn.Valid {
			return c.AbandonedOn.Time, true
		}
		return today, true
	default:
		end := c.periodEnd()
		if end.After(today) {
			end = today
		}
		return end, true
	}
}

func loadMutualContractInfo(q rowQuerier, contractID int64) (*mutualContractInfo, error) {
	return scanMutualContract(q.QueryRow(
		`SELECT `+mutualContractSelect+`
		   FROM contracts c JOIN users u ON u.id = c.user_id
		  WHERE c.id = ?`, contractID,
	))
}

// loadEligibleMutualContract 找到用户当前进行中的合约，并校验严格模式与次日仍在周期内。
func loadEligibleMutualContract(q rowQuerier, userID int64, today time.Time) (*mutualContractInfo, string, error) {
	ds := today.Format("2006-01-02")
	c, err := scanMutualContract(q.QueryRow(
		`SELECT `+mutualContractSelect+`
		   FROM contracts c JOIN users u ON u.id = c.user_id
		  WHERE c.user_id = ? AND c.status = 'active'
		    AND c.start_date <= ?
		    AND DATE_ADD(c.start_date, INTERVAL c.period_days - 1 DAY) >= ?
		  ORDER BY c.id DESC LIMIT 1`,
		userID, ds, ds,
	))
	if err == sql.ErrNoRows {
		return nil, "需要先有一个进行中的合约", nil
	}
	if err != nil {
		return nil, "", err
	}
	if msg := mutualEligibilityMessage(c, today); msg != "" {
		return nil, msg, nil
	}
	return c, "", nil
}

// loadEligibleMutualContractLocked 与 loadEligibleMutualContract 相同，但使用 FOR UPDATE 读取最新已提交状态。
func loadEligibleMutualContractLocked(q rowQuerier, userID int64, today time.Time) (*mutualContractInfo, string, error) {
	ds := today.Format("2006-01-02")
	c, err := scanMutualContract(q.QueryRow(
		`SELECT `+mutualContractSelect+`
		   FROM contracts c JOIN users u ON u.id = c.user_id
		  WHERE c.user_id = ? AND c.status = 'active'
		    AND c.start_date <= ?
		    AND DATE_ADD(c.start_date, INTERVAL c.period_days - 1 DAY) >= ?
		  ORDER BY c.id DESC LIMIT 1 FOR UPDATE`,
		userID, ds, ds,
	))
	if err == sql.ErrNoRows {
		return nil, "需要先有一个进行中的合约", nil
	}
	if err != nil {
		return nil, "", err
	}
	if msg := mutualEligibilityMessage(c, today); msg != "" {
		return nil, msg, nil
	}
	return c, "", nil
}

// lockContractsForMutual 按合约 ID 升序加锁，避免邀请/接受互相死锁。
func lockContractsForMutual(tx *sql.Tx, id1, id2 int64) error {
	if id1 > id2 {
		id1, id2 = id2, id1
	}
	rows, err := tx.Query(
		"SELECT id FROM contracts WHERE id IN (?, ?) ORDER BY id FOR UPDATE", id1, id2,
	)
	if err != nil {
		return err
	}
	for rows.Next() {
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	return nil
}

// lockFriendshipForMutual 锁定好友关系行，避免与解除好友并发产生非好友关系。
func lockFriendshipForMutual(tx *sql.Tx, userID, friendID int64) (bool, error) {
	var id int64
	err := tx.QueryRow(
		"SELECT id FROM friendships WHERE user_id = ? AND friend_id = ? FOR UPDATE",
		userID, friendID,
	).Scan(&id)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// loadOpenMutualRelationsForContractsForUpdate 锁定读取两个合约上所有 pending/active 关系（最新已提交）。
func loadOpenMutualRelationsForContractsForUpdate(tx *sql.Tx, c1, c2 int64) ([]*mutualRelation, error) {
	rows, err := tx.Query(
		`SELECT `+mutualSelect+` FROM mutual_supervisions
		  WHERE (contract_a_id IN (?, ?) OR contract_b_id IN (?, ?))
		    AND status IN (?, ?)
		  ORDER BY id FOR UPDATE`,
		c1, c2, c1, c2, mutualStatusPending, mutualStatusActive,
	)
	if err != nil {
		return nil, err
	}
	list := make([]*mutualRelation, 0)
	for rows.Next() {
		rel, err := scanMutualRelation(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, rel)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return list, nil
}

func mutualEligibilityMessage(c *mutualContractInfo, today time.Time) string {
	if c == nil {
		return "需要先有一个进行中的合约"
	}
	if c.Status != "active" || today.Before(c.StartDate) || today.After(c.periodEnd()) {
		return "合约不在进行中，无法开启互相监督"
	}
	if !c.Strict {
		return "互相监督要求双方合约都开启严格模式"
	}
	if c.periodEnd().Before(today.AddDate(0, 0, 1)) {
		return "合约明天就结束了，无法开启互相监督"
	}
	return ""
}

// ---------- 监督通知收件人 ----------

// contractSupervisorRecipients 返回应收到严格模式/合约级通知的人：分享监督者 + 当前或今日仍有效的互相监督伙伴（去重）。
func contractSupervisorRecipients(contractID int64) ([]int64, error) {
	today := todayDate().Format("2006-01-02")
	rows, err := db.Query(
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

// isMutualPartnerWithAccess 判断 viewer 是否以互相监督伙伴身份拥有合约只读访问权：
// 关系 active，或关系 ended 但仍覆盖今天，或仍分配给 viewer 待确认的打卡。
func isMutualPartnerWithAccess(viewerID, contractID int64) (bool, error) {
	var n int
	today := todayDate().Format("2006-01-02")
	cutoff := pendingCutoffDate(todayDate()).Format("2006-01-02")
	err := db.QueryRow(
		`SELECT COUNT(*) FROM mutual_supervisions ms
		  WHERE (ms.contract_a_id = ? OR ms.contract_b_id = ?)
		    AND ((ms.contract_a_id = ? AND ms.user_b_id = ?) OR (ms.contract_b_id = ? AND ms.user_a_id = ?))
		    AND ms.effective_from IS NOT NULL AND ms.effective_from <= ?
		    AND (ms.status = 'active'
		         OR (ms.status = 'ended' AND ms.effective_to IS NOT NULL AND ms.effective_to >= ?)
		         OR EXISTS (
		             SELECT 1 FROM checkins ck
		              WHERE ck.contract_id = ? AND ck.approver_id = ? AND ck.status = 'pending'
		                AND ck.checkin_date >= ?))`,
		contractID, contractID,
		contractID, viewerID, contractID, viewerID,
		today, today, contractID, viewerID, cutoff,
	).Scan(&n)
	return n > 0, err
}

// ---------- 关系结束与待确认清理 ----------

func expirePendingCheckinsForContract(contractID int64) error {
	_, err := db.Exec(
		"UPDATE checkins SET status = ? WHERE contract_id = ? AND status = ?",
		checkinExpired, contractID, checkinPending,
	)
	return err
}

func mutualEndSeverity(reason string) string {
	switch reason {
	case mutualReasonUnilateral, mutualReasonUnfriend:
		return severityCritical
	case mutualReasonFailed, mutualReasonAbandoned:
		return severityWarn
	default:
		return severityInfo
	}
}

func mutualEndBody(actorAccount, endedTitle, recipientTitle, reason string, effectiveTo time.Time, today time.Time) string {
	actor := actorText(actorAccount)
	switch reason {
	case mutualReasonUnilateral:
		return fmt.Sprintf(
			"%s 解除了与你的互相监督（合约「%s」）。今天仍按互相监督处理，明天起你恢复自我报告。",
			actor, endedTitle,
		)
	case mutualReasonUnfriend:
		return fmt.Sprintf(
			"%s 解除了好友关系，互相监督随之解除。今天仍按互相监督处理，明天起你恢复自我报告。",
			actor,
		)
	case mutualReasonFailed:
		if effectiveTo.Before(today) {
			return fmt.Sprintf(
				"%s 的合约「%s」已认输，互相监督随之结束，你已恢复自我报告。",
				actor, endedTitle,
			)
		}
		return fmt.Sprintf(
			"%s 的合约「%s」已认输，互相监督随之结束。今天仍按互相监督处理，明天起你恢复自我报告。",
			actor, endedTitle,
		)
	case mutualReasonAbandoned:
		if effectiveTo.Before(today) {
			return fmt.Sprintf(
				"%s 的合约「%s」已和平退出，互相监督随之结束，你已恢复自我报告。",
				actor, endedTitle,
			)
		}
		return fmt.Sprintf(
			"%s 的合约「%s」已和平退出，互相监督随之结束。今天仍按互相监督处理，明天起你恢复自我报告。",
			actor, endedTitle,
		)
	default:
		if effectiveTo.Before(today) {
			return fmt.Sprintf(
				"%s 的合约「%s」已结束，互相监督随之结束，你已恢复自我报告。",
				actor, endedTitle,
			)
		}
		return fmt.Sprintf(
			"%s 的合约「%s」已结束，互相监督随之结束。今天仍按互相监督处理，明天起你恢复自我报告。",
			actor, endedTitle,
		)
	}
}

func notifyMutualEnded(recipientID, actorID, recipientContractID int64, actorAccount, endedTitle, reason string, effectiveTo, today time.Time) {
	body := mutualEndBody(actorAccount, endedTitle, "", reason, effectiveTo, today)
	createNotification(recipientID, "mutual_ended", mutualEndSeverity(reason), actorID, recipientContractID, body)
}

// cancelPendingInvitesForContract 合约结束/退出时取消涉及它的待处理邀请。
func cancelPendingInvitesForContract(contractID int64, reason string) error {
	rows, err := db.Query(
		`SELECT `+mutualSelect+` FROM mutual_supervisions
		  WHERE (contract_a_id = ? OR contract_b_id = ?) AND status = 'pending'`,
		contractID, contractID,
	)
	if err != nil {
		return err
	}
	list := make([]*mutualRelation, 0)
	for rows.Next() {
		r, err := scanMutualRelation(rows)
		if err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	today := todayDate()
	endedContract, err := loadMutualContractInfo(db, contractID)
	if err != nil {
		return err
	}
	for _, r := range list {
		if _, err := db.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, ended_at = CURRENT_TIMESTAMP, ended_by = 0, end_reason = ?
			  WHERE id = ? AND status = 'pending'`,
			mutualStatusCancelled, reason, r.ID,
		); err != nil {
			return err
		}
		otherUser := r.partnerUser(endedContract.UserID)
		otherContract := r.partnerContract(contractID)
		otherInfo, err := loadMutualContractInfo(db, otherContract)
		if err != nil {
			continue
		}
		if otherInfo.stillRunning(today) {
			createNotification(
				otherUser, "mutual_cancelled", severityInfo, endedContract.UserID, otherContract,
				fmt.Sprintf("%s 的合约「%s」已结束，互相监督邀请已取消。", actorText(endedContract.Account), endedContract.Title),
			)
		}
	}
	return nil
}

// endMutualPairsForContract 在合约结束/退出/认输时结束涉及它的 active 关系；
// effectiveTo 当天仍按互相监督口径处理，次日对方恢复自我报告。
func endMutualPairsForContract(contractID int64, effectiveTo time.Time, reason string) error {
	if err := cancelPendingInvitesForContract(contractID, reason); err != nil {
		return err
	}
	rows, err := db.Query(
		`SELECT `+mutualSelect+` FROM mutual_supervisions
		  WHERE (contract_a_id = ? OR contract_b_id = ?) AND status = 'active'`,
		contractID, contractID,
	)
	if err != nil {
		return err
	}
	list := make([]*mutualRelation, 0)
	for rows.Next() {
		r, err := scanMutualRelation(rows)
		if err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	today := todayDate()
	endedContract, err := loadMutualContractInfo(db, contractID)
	if err != nil {
		return err
	}
	for _, r := range list {
		if _, err := db.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, effective_to = ?, ended_at = CURRENT_TIMESTAMP, end_reason = ?
			  WHERE id = ? AND status = 'active'`,
			mutualStatusEnded, effectiveTo.Format("2006-01-02"), reason, r.ID,
		); err != nil {
			return err
		}
		otherUser := r.partnerUser(endedContract.UserID)
		otherContract := r.partnerContract(contractID)
		otherInfo, err := loadMutualContractInfo(db, otherContract)
		if err != nil {
			continue
		}
		if otherInfo.stillRunning(today) {
			notifyMutualEnded(otherUser, endedContract.UserID, otherContract,
				endedContract.Account, endedContract.Title, reason, effectiveTo, today)
		}
	}
	return nil
}

// ---------- 视图 ----------

type mutualUserView struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
}

type mutualInviteView struct {
	ID                 int64          `json:"id"`
	Direction          string         `json:"direction"` // incoming / outgoing
	User               mutualUserView `json:"user"`
	MyContractID       int64          `json:"myContractId"`
	MyContractTitle    string         `json:"myContractTitle"`
	OtherContractID    int64          `json:"otherContractId"`
	OtherContractTitle string         `json:"otherContractTitle"`
	CreatedAt          int64          `json:"createdAt"`
}

type mutualCurrentView struct {
	ID                    int64          `json:"id"`
	Status                string         `json:"status"`
	Partner               mutualUserView `json:"partner"`
	PartnerContractID     int64          `json:"partnerContractId"`
	PartnerContractTitle  string         `json:"partnerContractTitle"`
	PartnerContractStatus string         `json:"partnerContractStatus"`
	EffectiveFrom         string         `json:"effectiveFrom,omitempty"`
	EffectiveTo           string         `json:"effectiveTo,omitempty"`
	PendingForMe          int            `json:"pendingForMe"`
	PendingForPartner     int            `json:"pendingForPartner"`
}

type mutualView struct {
	Incoming     []mutualInviteView `json:"incoming"`
	Outgoing     []mutualInviteView `json:"outgoing"`
	Current      *mutualCurrentView `json:"current,omitempty"`
	PendingForMe int                `json:"pendingForMe"`
}

func loadMutualUserView(viewerID, targetID int64) (mutualUserView, error) {
	var v mutualUserView
	err := db.QueryRow(
		`SELECT u.id, COALESCE(u.account, ''), `+displayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.id = ?`, viewerID, targetID,
	).Scan(&v.ID, &v.Account, &v.Name)
	return v, err
}

func countEffectivePendingForApprover(approverID int64, today time.Time) (int, error) {
	var n int
	err := db.QueryRow(
		`SELECT COUNT(*) FROM checkins
		  WHERE approver_id = ? AND status = ? AND checkin_date >= ?`,
		approverID, checkinPending, pendingCutoffDate(today).Format("2006-01-02"),
	).Scan(&n)
	return n, err
}

func countEffectivePendingForContract(contractID int64, today time.Time) (int, error) {
	var n int
	err := db.QueryRow(
		`SELECT COUNT(*) FROM checkins
		  WHERE contract_id = ? AND status = ? AND checkin_date >= ?`,
		contractID, checkinPending, pendingCutoffDate(today).Format("2006-01-02"),
	).Scan(&n)
	return n, err
}

func buildMutualView(me int64) (*mutualView, error) {
	today := todayDate()
	out := &mutualView{
		Incoming: make([]mutualInviteView, 0),
		Outgoing: make([]mutualInviteView, 0),
	}

	rows, err := db.Query(
		`SELECT `+mutualSelect+`, CAST(UNIX_TIMESTAMP(created_at) AS SIGNED)
		   FROM mutual_supervisions
		  WHERE (user_a_id = ? OR user_b_id = ?) AND status = ?
		  ORDER BY id DESC`,
		me, me, mutualStatusPending,
	)
	if err != nil {
		return nil, err
	}
	type inviteRow struct {
		rel       *mutualRelation
		createdAt int64
	}
	invites := make([]inviteRow, 0)
	for rows.Next() {
		var r mutualRelation
		var createdAt int64
		if err := rows.Scan(
			&r.ID, &r.ContractAID, &r.ContractBID, &r.UserAID, &r.UserBID, &r.Status, &r.InvitedBy,
			&r.EffectiveFrom, &r.EffectiveTo, &r.CreatedAt, &r.AcceptedAt, &r.EndedAt, &r.EndedBy, &r.EndReason,
			&createdAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		invites = append(invites, inviteRow{rel: &r, createdAt: createdAt})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for _, ir := range invites {
		r := ir.rel
		otherUser := r.partnerUser(me)
		other, err := loadMutualUserView(me, otherUser)
		if err != nil {
			continue
		}
		myContractID := r.contractForUser(me)
		otherContractID := r.contractForUser(otherUser)
		myTitle, otherTitle := "", ""
		if c, err := loadMutualContractInfo(db, myContractID); err == nil {
			myTitle = c.Title
		}
		if c, err := loadMutualContractInfo(db, otherContractID); err == nil {
			otherTitle = c.Title
		}
		direction := "incoming"
		if r.InvitedBy == me {
			direction = "outgoing"
		}
		v := mutualInviteView{
			ID: r.ID, Direction: direction, User: other,
			MyContractID: myContractID, MyContractTitle: myTitle,
			OtherContractID: otherContractID, OtherContractTitle: otherTitle,
			CreatedAt: ir.createdAt,
		}
		if direction == "outgoing" {
			out.Outgoing = append(out.Outgoing, v)
		} else {
			out.Incoming = append(out.Incoming, v)
		}
	}

	var r mutualRelation
	err = db.QueryRow(
		`SELECT `+mutualSelect+`
		   FROM mutual_supervisions
		  WHERE (user_a_id = ? OR user_b_id = ?)
		    AND (status = ? OR (status = ? AND effective_to IS NOT NULL AND effective_to >= ?))
		  ORDER BY id DESC LIMIT 1`,
		me, me, mutualStatusActive, mutualStatusEnded, today.Format("2006-01-02"),
	).Scan(
		&r.ID, &r.ContractAID, &r.ContractBID, &r.UserAID, &r.UserBID, &r.Status, &r.InvitedBy,
		&r.EffectiveFrom, &r.EffectiveTo, &r.CreatedAt, &r.AcceptedAt, &r.EndedAt, &r.EndedBy, &r.EndReason,
	)
	if err == nil {
		partnerID := r.partnerUser(me)
		partner, perr := loadMutualUserView(me, partnerID)
		if perr == nil {
			myContractID := r.contractForUser(me)
			partnerContractID := r.contractForUser(partnerID)
			pc, _ := loadMutualContractInfo(db, partnerContractID)
			cur := &mutualCurrentView{
				ID: r.ID, Status: r.Status, Partner: partner,
				PartnerContractID: partnerContractID,
			}
			if pc != nil {
				cur.PartnerContractTitle = pc.Title
				cur.PartnerContractStatus = pc.Status
			}
			if r.EffectiveFrom.Valid {
				cur.EffectiveFrom = r.EffectiveFrom.Time.Format("2006-01-02")
			}
			if r.EffectiveTo.Valid {
				cur.EffectiveTo = r.EffectiveTo.Time.Format("2006-01-02")
			}
			cur.PendingForMe, _ = countEffectivePendingForApprover(me, today)
			cur.PendingForPartner, _ = countEffectivePendingForContract(myContractID, today)
			out.Current = cur
		}
	} else if err != sql.ErrNoRows {
		return nil, err
	}

	out.PendingForMe, err = countEffectivePendingForApprover(me, today)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------- 接口 ----------

func handleGetMutual(w http.ResponseWriter, r *http.Request) {
	v, err := buildMutualView(currentUser(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取互相监督失败")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleInviteMutual 发起互相监督邀请；会替换自己合约上旧的挂起邀请。
func handleInviteMutual(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	var req struct {
		FriendID int64 `json:"friendId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.FriendID <= 0 {
		writeError(w, http.StatusBadRequest, "请选择好友")
		return
	}
	if req.FriendID == me {
		writeError(w, http.StatusBadRequest, "不能邀请自己")
		return
	}

	today := todayDate()
	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}
	defer tx.Rollback()

	myContract, msg, err := loadEligibleMutualContract(tx, me, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, "你的"+msg)
		return
	}
	friendContract, msg, err := loadEligibleMutualContract(tx, req.FriendID, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, "对方的"+msg)
		return
	}

	// 按固定顺序锁合约 → 好友关系 → 互相监督关系，再锁定重读校验，避免并发穿透。
	if err := lockContractsForMutual(tx, myContract.ID, friendContract.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}
	friends, err := lockFriendshipForMutual(tx, me, req.FriendID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}
	if !friends {
		writeError(w, http.StatusBadRequest, "只能邀请好友开启互相监督")
		return
	}
	myContract, msg, err = loadEligibleMutualContractLocked(tx, me, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, "你的"+msg)
		return
	}
	friendContract, msg, err = loadEligibleMutualContractLocked(tx, req.FriendID, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, "对方的"+msg)
		return
	}

	open, err := loadOpenMutualRelationsForContractsForUpdate(tx, myContract.ID, friendContract.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}
	for _, rel := range open {
		involvesMe := rel.ContractAID == myContract.ID || rel.ContractBID == myContract.ID
		involvesFriend := rel.ContractAID == friendContract.ID || rel.ContractBID == friendContract.ID
		if involvesFriend && !involvesMe {
			writeError(w, http.StatusConflict, "对方当前已有进行中或待处理的互相监督关系")
			return
		}
		if involvesMe && rel.Status == mutualStatusActive {
			writeError(w, http.StatusConflict, "你的合约已有互相监督伙伴，请先解除")
			return
		}
	}

	type cancelledNotice struct {
		userID     int64
		contractID int64
	}
	notices := make([]cancelledNotice, 0)
	for _, rel := range open {
		involvesMe := rel.ContractAID == myContract.ID || rel.ContractBID == myContract.ID
		if !involvesMe || rel.Status != mutualStatusPending {
			continue
		}
		if _, err := tx.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, ended_at = CURRENT_TIMESTAMP, ended_by = ?, end_reason = ?
			  WHERE id = ? AND status = ?`,
			mutualStatusCancelled, me, mutualReasonReplaced, rel.ID, mutualStatusPending,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "邀请失败")
			return
		}
		other := rel.partnerUser(me)
		if other != req.FriendID {
			notices = append(notices, cancelledNotice{userID: other, contractID: rel.contractForUser(other)})
		}
	}

	// 统一按用户 ID 排序存 A/B，方便查询。
	userA, contractA := me, myContract.ID
	userB, contractB := req.FriendID, friendContract.ID
	if userA > userB {
		userA, userB = userB, userA
		contractA, contractB = contractB, contractA
	}
	res, err := tx.Exec(
		`INSERT INTO mutual_supervisions
		        (contract_a_id, contract_b_id, user_a_id, user_b_id, status, invited_by)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		contractA, contractB, userA, userB, mutualStatusPending, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "邀请失败")
		return
	}

	for _, n := range notices {
		createNotification(
			n.userID, "mutual_cancelled", severityInfo, me, n.contractID,
			fmt.Sprintf("%s 取消了之前的互相监督邀请。", actorText(currentAuth(r).Account)),
		)
	}
	createNotification(
		req.FriendID, "mutual_invited", severityInfo, me, friendContract.ID,
		fmt.Sprintf("%s 邀请你在合约「%s」上开启互相监督，接受后从明天起你们的打卡需要对方确认。",
			actorText(currentAuth(r).Account), friendContract.Title),
	)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "status": mutualStatusPending})
}

func handleAcceptMutualInvite(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "邀请 ID 无效")
		return
	}
	today := todayDate()
	tomorrow := today.AddDate(0, 0, 1)

	// 先非锁定读取邀请以拿到双方合约 ID；真正校验在锁定合约/好友/关系之后重做。
	pre, err := loadMutualRelationByID(db, id, false)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取邀请失败")
		return
	}
	if pre.Status != mutualStatusPending {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if pre.InvitedBy == me || (pre.UserAID != me && pre.UserBID != me) {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	inviterID := pre.partnerUser(me)
	myContractID := pre.contractForUser(me)
	inviterContractID := pre.contractForUser(inviterID)

	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	defer tx.Rollback()

	if err := lockContractsForMutual(tx, myContractID, inviterContractID); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	friends, err := lockFriendshipForMutual(tx, me, inviterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if !friends {
		writeError(w, http.StatusForbidden, "你们已不是好友，无法接受邀请")
		return
	}
	rel, err := loadMutualRelationByID(tx, id, true)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取邀请失败")
		return
	}
	if rel.Status != mutualStatusPending {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if rel.InvitedBy == me || (rel.UserAID != me && rel.UserBID != me) {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	inviterID = rel.partnerUser(me)
	myContractID = rel.contractForUser(me)
	inviterContractID = rel.contractForUser(inviterID)

	myContract, msg, err := loadEligibleMutualContractLocked(tx, me, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if msg != "" || myContract.ID != myContractID {
		if msg == "" {
			msg = "合约已变化"
		}
		writeError(w, http.StatusConflict, "你的"+msg)
		return
	}
	inviterContract, msg, err := loadEligibleMutualContractLocked(tx, inviterID, today)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if msg != "" || inviterContract.ID != inviterContractID {
		if msg == "" {
			msg = "合约已变化"
		}
		writeError(w, http.StatusConflict, "对方的"+msg)
		return
	}

	open, err := loadOpenMutualRelationsForContractsForUpdate(tx, myContractID, inviterContractID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	for _, other := range open {
		if other.ID != id {
			writeError(w, http.StatusConflict, "双方中有一方已有其他进行中或待处理的互相监督关系")
			return
		}
	}

	res, err := tx.Exec(
		`UPDATE mutual_supervisions
		    SET status = ?, accepted_at = CURRENT_TIMESTAMP, effective_from = ?, effective_to = NULL
		  WHERE id = ? AND status = ?`,
		mutualStatusActive, tomorrow.Format("2006-01-02"), id, mutualStatusPending,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}

	createNotification(
		inviterID, "mutual_accepted", severityInfo, me, inviterContractID,
		fmt.Sprintf("%s 接受了你的互相监督邀请，从 %s 起你们的打卡需要对方确认。",
			actorText(currentAuth(r).Account), tomorrow.Format("2006-01-02")),
	)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "effectiveFrom": tomorrow.Format("2006-01-02")})
}

func handleDeclineMutualInvite(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "邀请 ID 无效")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "拒绝邀请失败")
		return
	}
	defer tx.Rollback()

	rel, err := loadMutualRelationByID(tx, id, true)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取邀请失败")
		return
	}
	if rel.Status != mutualStatusPending {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if rel.InvitedBy == me || (rel.UserAID != me && rel.UserBID != me) {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	inviterID := rel.partnerUser(me)
	inviterContractID := rel.contractForUser(inviterID)

	res, err := tx.Exec(
		`UPDATE mutual_supervisions
		    SET status = ?, ended_at = CURRENT_TIMESTAMP, ended_by = ?, end_reason = ?
		  WHERE id = ? AND status = ?`,
		mutualStatusDeclined, me, mutualReasonDeclined, id, mutualStatusPending,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "拒绝邀请失败")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "拒绝邀请失败")
		return
	}
	createNotification(
		inviterID, "mutual_declined", severityInfo, me, inviterContractID,
		fmt.Sprintf("%s 拒绝了你的互相监督邀请。", actorText(currentAuth(r).Account)),
	)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleCancelMutualInvite(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "邀请 ID 无效")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "取消邀请失败")
		return
	}
	defer tx.Rollback()

	rel, err := loadMutualRelationByID(tx, id, true)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "邀请不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取邀请失败")
		return
	}
	if rel.Status != mutualStatusPending {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if rel.InvitedBy != me {
		writeError(w, http.StatusForbidden, "只能取消自己发出的邀请")
		return
	}
	otherID := rel.partnerUser(me)
	otherContractID := rel.contractForUser(otherID)

	res, err := tx.Exec(
		`UPDATE mutual_supervisions
		    SET status = ?, ended_at = CURRENT_TIMESTAMP, ended_by = ?, end_reason = ?
		  WHERE id = ? AND status = ?`,
		mutualStatusCancelled, me, mutualReasonCancelled, id, mutualStatusPending,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "取消邀请失败")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusConflict, "邀请已处理")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "取消邀请失败")
		return
	}
	createNotification(
		otherID, "mutual_cancelled", severityInfo, me, otherContractID,
		fmt.Sprintf("%s 取消了互相监督邀请。", actorText(currentAuth(r).Account)),
	)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleEndMutual 单方解除互相监督，次日生效。
func handleEndMutual(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	today := todayDate()
	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解除失败")
		return
	}
	defer tx.Rollback()

	rows, err := tx.Query(
		`SELECT `+mutualSelect+` FROM mutual_supervisions
		  WHERE (user_a_id = ? OR user_b_id = ?) AND status = ? FOR UPDATE`,
		me, me, mutualStatusActive,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解除失败")
		return
	}
	list := make([]*mutualRelation, 0)
	for rows.Next() {
		rel, err := scanMutualRelation(rows)
		if err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "解除失败")
			return
		}
		list = append(list, rel)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "解除失败")
		return
	}
	rows.Close()
	if len(list) == 0 {
		writeError(w, http.StatusConflict, "当前没有进行中的互相监督")
		return
	}

	for _, rel := range list {
		if _, err := tx.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, effective_to = ?, ended_at = CURRENT_TIMESTAMP, ended_by = ?, end_reason = ?
			  WHERE id = ? AND status = ?`,
			mutualStatusEnded, today.Format("2006-01-02"), me, mutualReasonUnilateral, rel.ID, mutualStatusActive,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "解除失败")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "解除失败")
		return
	}

	for _, rel := range list {
		partnerID := rel.partnerUser(me)
		partnerContractID := rel.contractForUser(partnerID)
		myContractID := rel.contractForUser(me)
		title := ""
		if c, err := loadMutualContractInfo(db, myContractID); err == nil {
			title = c.Title
		}
		if rel.EffectiveFrom.Valid && today.Before(rel.EffectiveFrom.Time) {
			createNotification(partnerID, "mutual_ended", severityCritical, me, partnerContractID,
				fmt.Sprintf("%s 解除了与你的互相监督（尚未生效）。", actorText(currentAuth(r).Account)))
			continue
		}
		notifyMutualEnded(partnerID, me, partnerContractID, currentAuth(r).Account, title,
			mutualReasonUnilateral, today, today)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "effectiveTo": today.Format("2006-01-02")})
}
