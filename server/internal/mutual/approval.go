package mutual

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"checkin/internal/auth"
	"checkin/internal/notify"
	"checkin/internal/platform"
	"checkin/internal/profile"
	"checkin/internal/quota"
)

// ---------- 审批辅助 ----------

type pendingGoalItem struct {
	ID            int64
	GoalKey       string
	GoalName      string
	Quota         int64
	ResubmitCount int
	SubmittedAt   int64
}

// checkinApprovalRequired 判断某个合约今天提交的打卡是否需要对方确认。
// 认输后的打卡仅记录、不再审批；其余看今天是否落在互相监督有效区间内。
func CheckinApprovalRequired(contractID int64, contractStatus string, today time.Time) (bool, int64, error) {
	if contractStatus == "failed" {
		return false, 0, nil
	}
	rel, err := findMutualCoveringDate(platform.DB, contractID, today)
	if err == sql.ErrNoRows {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	// 扫描器尚未结束关系时，也要按双方合约的实际结束日判断：
	// 结束日当天仍审批，次日起不再审批。
	a, err := LoadMutualContractInfo(platform.DB, rel.ContractAID)
	if err != nil {
		return false, 0, err
	}
	b, err := LoadMutualContractInfo(platform.DB, rel.ContractBID)
	if err != nil {
		return false, 0, err
	}
	endA, _ := a.mutualActiveEnd(today)
	endB, _ := b.mutualActiveEnd(today)
	if today.After(endA) || today.After(endB) {
		return false, 0, nil
	}
	partner := rel.UserBID
	if contractID == rel.ContractBID {
		partner = rel.UserAID
	}
	return true, partner, nil
}

// loadPendingGoalItems 读取某合约某日仍待确认的目标，并补上当前目标名。
func loadPendingGoalItems(q platform.RowQuerier, contractID int64, date time.Time, approverID int64) ([]pendingGoalItem, error) {
	rows, err := platform.DB.Query(
		`SELECT id, goal_key, quota, resubmit_count,
		        DATE_FORMAT(submitted_at, '%Y-%m-%d %H:%i:%s')
		   FROM checkins
		  WHERE contract_id = ? AND checkin_date = ? AND approver_id = ? AND status = ?
		  ORDER BY id`,
		contractID, date.Format("2006-01-02"), approverID, quota.CheckinPending,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	names, err := loadGoalNames(contractID)
	if err != nil {
		return nil, err
	}
	items := make([]pendingGoalItem, 0)
	for rows.Next() {
		var it pendingGoalItem
		var submitted sql.NullString
		if err := rows.Scan(&it.ID, &it.GoalKey, &it.Quota, &it.ResubmitCount, &submitted); err != nil {
			return nil, err
		}
		it.GoalName = names[it.GoalKey]
		if it.GoalName == "" {
			it.GoalName = it.GoalKey
		}
		if submitted.Valid {
			it.SubmittedAt = platform.DBUnixFromUTC(submitted.String)
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func loadGoalNames(contractID int64) (map[string]string, error) {
	goals, err := quota.LoadGoals(contractID)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(goals))
	for _, g := range goals {
		names[g.Key] = g.Name // loadGoals 按 id 升序，最后一条即最新名
	}
	return names, nil
}

func pendingGoalNames(items []pendingGoalItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.GoalName)
	}
	return out
}

func buildPendingBody(ownerAccount, contractTitle string, date time.Time, items []pendingGoalItem) string {
	allResubmitted := len(items) > 0
	for _, it := range items {
		if it.ResubmitCount == 0 {
			allResubmitted = false
			break
		}
	}
	verb := "提交了"
	if allResubmitted {
		verb = "重新提交了"
	} else {
		for _, it := range items {
			if it.ResubmitCount > 0 {
				verb = "提交/重新提交了"
				break
			}
		}
	}
	last := ApprovalLastDay(date).Format("2006-01-02")
	return fmt.Sprintf(
		"%s %s合约「%s」%s 的 %d 个目标打卡，等待你确认：%s。请在 %s 前确认。",
		notify.ActorText(ownerAccount), verb, contractTitle, date.Format("2006-01-02"),
		len(items), strings.Join(pendingGoalNames(items), "、"), last,
	)
}

func findUnreadPendingNotification(approverID, ownerID, contractID int64, date time.Time) (int64, error) {
	var id int64
	err := platform.DB.QueryRow(
		`SELECT id FROM notifications
		  WHERE user_id = ? AND type = 'checkin_pending' AND actor_id = ?
		    AND contract_id = ? AND day = ? AND read_at IS NULL
		  ORDER BY id DESC LIMIT 1`,
		approverID, ownerID, contractID, date.Format("2006-01-02"),
	).Scan(&id)
	return id, err
}

// notifyCheckinPending 提醒审批人；同一合约同一天只保留一条未读待审批通知，有新提交时更新内容。
func NotifyCheckinPending(ownerID, approverID, contractID int64, ownerAccount, contractTitle string, date time.Time) {
	items, err := loadPendingGoalItems(platform.DB, contractID, date, approverID)
	if err != nil || len(items) == 0 {
		return
	}
	body := buildPendingBody(ownerAccount, contractTitle, date, items)
	id, err := findUnreadPendingNotification(approverID, ownerID, contractID, date)
	if err == nil {
		if _, err := platform.DB.Exec("UPDATE notifications SET body = ? WHERE id = ?", body, id); err != nil {
			fmt.Printf("更新待审批通知失败: %v\n", err)
		}
		return
	}
	if err != sql.ErrNoRows {
		fmt.Printf("查询待审批通知失败: %v\n", err)
		return
	}
	notify.InsertNotification(approverID, "checkin_pending", notify.SeverityInfo, ownerID, contractID, "", body, 0)
}

// refreshCheckinPendingAfterCancel 在本人撤回待确认打卡后刷新审批人的未读通知内容。
func RefreshCheckinPendingAfterCancel(ownerID, approverID, contractID int64, ownerAccount, contractTitle string, date time.Time) {
	id, err := findUnreadPendingNotification(approverID, ownerID, contractID, date)
	if err != nil {
		return
	}
	items, err := loadPendingGoalItems(platform.DB, contractID, date, approverID)
	if err != nil {
		return
	}
	body := ""
	if len(items) > 0 {
		body = buildPendingBody(ownerAccount, contractTitle, date, items)
	} else {
		body = fmt.Sprintf("%s 撤回了合约「%s」%s 的待确认打卡，无需再确认。",
			notify.ActorText(ownerAccount), contractTitle, date.Format("2006-01-02"))
	}
	_, _ = platform.DB.Exec("UPDATE notifications SET body = ? WHERE id = ?", body, id)
}

func notifyCheckinReviewed(ownerID, approverID, contractID int64, approverAccount, contractTitle string,
	date time.Time, approvedNames, rejectedNames []string, today time.Time) {
	parts := make([]string, 0, 2)
	if len(approvedNames) > 0 {
		parts = append(parts, fmt.Sprintf("确认了 %d 个目标（%s）", len(approvedNames), strings.Join(approvedNames, "、")))
	}
	if len(rejectedNames) > 0 {
		parts = append(parts, fmt.Sprintf("拒绝了 %d 个目标（%s）", len(rejectedNames), strings.Join(rejectedNames, "、")))
	}
	if len(parts) == 0 {
		return
	}
	body := fmt.Sprintf("%s 审核了合约「%s」%s 的打卡：%s。",
		notify.ActorText(approverAccount), contractTitle, date.Format("2006-01-02"), strings.Join(parts, "，"))
	if len(rejectedNames) > 0 {
		if date.Equal(today) {
			body += "被拒绝的目标今天结束前可以重新提交。"
		} else {
			body += "打卡日已过，被拒绝的目标不能重新提交。"
		}
	}
	severity := notify.SeverityInfo
	if len(rejectedNames) > 0 {
		severity = notify.SeverityWarn
	}
	notify.CreateNotification(ownerID, "checkin_reviewed", severity, approverID, contractID, body)
}

// ---------- 待审批列表 ----------

type pendingApprovalItem struct {
	ID            int64  `json:"id"`
	GoalKey       string `json:"goalKey"`
	GoalName      string `json:"goalName"`
	Quota         int64  `json:"quota"`
	ResubmitCount int    `json:"resubmitCount"`
	SubmittedAt   int64  `json:"submittedAt"`
}

type pendingApprovalGroup struct {
	ContractID      int64                 `json:"contractId"`
	ContractTitle   string                `json:"contractTitle"`
	Owner           MutualUserView        `json:"owner"`
	Date            string                `json:"date"`
	LastConfirmDate string                `json:"lastConfirmDate"`
	Items           []pendingApprovalItem `json:"items"`
}

type pendingApprovalsView struct {
	Groups []pendingApprovalGroup `json:"groups"`
	Total  int                    `json:"total"`
}

func HandleListPendingApprovals(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	today := platform.TodayDate()
	cutoff := PendingCutoffDate(today).Format("2006-01-02")

	rows, err := platform.DB.Query(
		`SELECT ck.id, ck.contract_id, ck.checkin_date, ck.goal_key, ck.quota, ck.resubmit_count,
		        DATE_FORMAT(ck.submitted_at, '%Y-%m-%d %H:%i:%s'),
		        c.title, c.user_id, COALESCE(u.account, ''), `+profile.DisplayNameExpr+`
		   FROM checkins ck
		   JOIN contracts c ON c.id = ck.contract_id
		   JOIN users u ON u.id = c.user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE ck.approver_id = ? AND ck.status = ? AND ck.checkin_date >= ?
		  ORDER BY ck.checkin_date ASC, ck.contract_id ASC, ck.id ASC`,
		me, me, quota.CheckinPending, cutoff,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取待审批打卡失败")
		return
	}
	defer rows.Close()

	namesCache := make(map[int64]map[string]string)
	groupKey := func(contractID int64, date string) string {
		return strconv.FormatInt(contractID, 10) + "|" + date
	}
	groups := make([]*pendingApprovalGroup, 0)
	byKey := make(map[string]*pendingApprovalGroup)
	for rows.Next() {
		var item pendingApprovalItem
		var contractID, ownerID int64
		var checkinDate time.Time
		var submitted sql.NullString
		var title, ownerAccount, ownerName string
		if err := rows.Scan(
			&item.ID, &contractID, &checkinDate, &item.GoalKey, &item.Quota, &item.ResubmitCount,
			&submitted, &title, &ownerID, &ownerAccount, &ownerName,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取待审批打卡失败")
			return
		}
		names, ok := namesCache[contractID]
		if !ok {
			names, err = loadGoalNames(contractID)
			if err != nil {
				platform.WriteError(w, http.StatusInternalServerError, "读取目标失败")
				return
			}
			namesCache[contractID] = names
		}
		item.GoalName = names[item.GoalKey]
		if item.GoalName == "" {
			item.GoalName = item.GoalKey
		}
		if submitted.Valid {
			item.SubmittedAt = platform.DBUnixFromUTC(submitted.String)
		}

		dateStr := checkinDate.Format("2006-01-02")
		key := groupKey(contractID, dateStr)
		g := byKey[key]
		if g == nil {
			g = &pendingApprovalGroup{
				ContractID: contractID, ContractTitle: title,
				Owner: MutualUserView{ID: ownerID, Account: ownerAccount, Name: ownerName},
				Date:  dateStr, LastConfirmDate: ApprovalLastDay(checkinDate).Format("2006-01-02"),
				Items: make([]pendingApprovalItem, 0),
			}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.Items = append(g.Items, item)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取待审批打卡失败")
		return
	}

	out := pendingApprovalsView{Groups: make([]pendingApprovalGroup, 0, len(groups))}
	for _, g := range groups {
		out.Groups = append(out.Groups, *g)
		out.Total += len(g.Items)
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// ---------- 批量确认 / 拒绝 ----------

type checkinDecisionItem struct {
	ID       int64  `json:"id"`
	Decision string `json:"decision"`
}

type checkinDecisionRow struct {
	ID            int64
	ContractID    int64
	CheckinDate   time.Time
	GoalKey       string
	Quota         int64
	Status        string
	ApproverID    sql.NullInt64
	ResubmitCount int
}

func HandleDecideCheckins(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	var req struct {
		Items []checkinDecisionItem `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 200 {
		platform.WriteError(w, http.StatusBadRequest, "请选择要处理的打卡")
		return
	}
	seen := make(map[int64]bool, len(req.Items))
	for _, it := range req.Items {
		if it.ID <= 0 || (it.Decision != quota.CheckinApproved && it.Decision != quota.CheckinRejected) {
			platform.WriteError(w, http.StatusBadRequest, "审批参数错误")
			return
		}
		if seen[it.ID] {
			platform.WriteError(w, http.StatusBadRequest, "请求中有重复的打卡")
			return
		}
		seen[it.ID] = true
	}

	today := platform.TodayDate()
	nowUTC := platform.UTCNowString()
	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "审批失败")
		return
	}
	defer tx.Rollback()

	rowsDecided := make([]checkinDecisionRow, 0, len(req.Items))
	for _, it := range req.Items {
		var row checkinDecisionRow
		err := tx.QueryRow(
			`SELECT id, contract_id, checkin_date, goal_key, quota, status, approver_id, resubmit_count
			   FROM checkins WHERE id = ? FOR UPDATE`, it.ID,
		).Scan(&row.ID, &row.ContractID, &row.CheckinDate, &row.GoalKey, &row.Quota,
			&row.Status, &row.ApproverID, &row.ResubmitCount)
		if err == sql.ErrNoRows {
			platform.WriteError(w, http.StatusNotFound, "打卡不存在")
			return
		}
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取打卡失败")
			return
		}
		if !row.ApproverID.Valid || row.ApproverID.Int64 != me {
			platform.WriteError(w, http.StatusForbidden, "只能审批分配给你的打卡")
			return
		}
		eff := EffectiveCheckinStatus(row.Status, row.CheckinDate, today)
		if eff != quota.CheckinPending {
			if eff == quota.CheckinExpired {
				platform.WriteError(w, http.StatusConflict, "已超过确认期，不能确认或拒绝")
			} else {
				platform.WriteError(w, http.StatusConflict, "该打卡已处理，不能重复操作")
			}
			return
		}
		res, err := tx.Exec(
			`UPDATE checkins
			    SET status = ?, decided_at = ?, decided_by = ?
			  WHERE id = ? AND status = ?`,
			it.Decision, nowUTC, me, row.ID, quota.CheckinPending,
		)
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "审批失败")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			platform.WriteError(w, http.StatusConflict, "打卡状态已变化，请刷新后重试")
			return
		}
		row.Status = it.Decision
		rowsDecided = append(rowsDecided, row)
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "审批失败")
		return
	}

	// 按合约 + 打卡日聚合通知；同一批操作给本人发一条结果通知。
	type groupKey struct {
		contractID int64
		date       string
	}
	order := make([]groupKey, 0)
	grouped := make(map[groupKey][]checkinDecisionRow)
	for _, row := range rowsDecided {
		k := groupKey{row.ContractID, row.CheckinDate.Format("2006-01-02")}
		if _, ok := grouped[k]; !ok {
			order = append(order, k)
		}
		grouped[k] = append(grouped[k], row)
	}
	approverAccount := auth.CurrentAuth(r).Account
	for _, k := range order {
		rows := grouped[k]
		info, err := LoadMutualContractInfo(platform.DB, k.contractID)
		if err != nil {
			continue
		}
		names, err := loadGoalNames(k.contractID)
		if err != nil {
			continue
		}
		approvedNames := make([]string, 0)
		rejectedNames := make([]string, 0)
		for _, row := range rows {
			name := names[row.GoalKey]
			if name == "" {
				name = row.GoalKey
			}
			if row.Status == quota.CheckinApproved {
				approvedNames = append(approvedNames, name)
			} else {
				rejectedNames = append(rejectedNames, name)
			}
		}
		date, err := time.ParseInLocation("2006-01-02", k.date, time.Local)
		if err != nil {
			continue
		}
		notifyCheckinReviewed(info.UserID, me, k.contractID, approverAccount, info.Title,
			date, approvedNames, rejectedNames, today)
	}

	approved, rejected := 0, 0
	for _, row := range rowsDecided {
		if row.Status == quota.CheckinApproved {
			approved++
		} else {
			rejected++
		}
	}
	platform.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "approved": approved, "rejected": rejected})
}
