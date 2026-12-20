package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"checkin/internal/auth"
	mutualpkg "checkin/internal/mutual"
	"checkin/internal/notify"
	"checkin/internal/platform"
	"checkin/internal/profile"
	"checkin/internal/quota"
	"checkin/internal/social"
)

type contractShareView struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
	Shared  bool   `json:"shared"`
	Mutual  bool   `json:"mutual,omitempty"`
}

type supervisedItem struct {
	ID               int64  `json:"id"`
	Title            string `json:"title"`
	Status           string `json:"status"`
	StartDate        string `json:"startDate"`
	PeriodDays       int    `json:"periodDays"`
	OwnerAccount     string `json:"ownerAccount"`
	OwnerName        string `json:"ownerName"`
	SubmissionState  string `json:"submissionState"`
	Deadline         string `json:"deadline"`
	Mutual           bool   `json:"mutual,omitempty"`
	PendingApprovals int    `json:"pendingApprovals,omitempty"`
}

// ---------- 免登录监督链接 ----------

// handleCreateSupervisor 生成或复用一条只读分享链接；只在合约进行中可用。
func HandleCreateSupervisor(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	cur, err := loadContractRule(auth.CurrentUser(r), id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能新增监督链接")
		return
	}

	var token string
	err = platform.DB.QueryRow("SELECT token FROM supervisors WHERE contract_id = ? LIMIT 1", id).Scan(&token)
	if err == nil {
		platform.WriteJSON(w, http.StatusOK, map[string]string{"token": token})
		return
	}
	if err != sql.ErrNoRows {
		platform.WriteError(w, http.StatusInternalServerError, "读取监督链接失败")
		return
	}

	token = platform.NewUUID()
	if _, err := platform.DB.Exec("INSERT INTO supervisors (contract_id, token) VALUES (?, ?)", id, token); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "创建监督链接失败")
		return
	}
	platform.WriteJSON(w, http.StatusCreated, map[string]string{"token": token})
}

// dayGoalView 是某一天某个目标的状态；CheckinID 仅在审批人可处理时返回。
type dayGoalView struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	Quota         int64  `json:"quota"`
	Status        string `json:"status"`
	CheckinID     int64  `json:"checkinId,omitempty"`
	ResubmitCount int    `json:"resubmitCount,omitempty"`
	CanDecide     bool   `json:"canDecide,omitempty"`
}

type dayGoalsView struct {
	Date  string        `json:"date"`
	Goals []dayGoalView `json:"goals"`
}

// buildDayGoalViews 按天展开目标及审批状态，供监督页切换日期查看与审批。
func buildDayGoalViews(dates []string, goals []quota.GoalVersion, records map[string]map[string]checkinRecord, viewerID int64, today time.Time) []dayGoalsView {
	out := make([]dayGoalsView, 0, len(dates))
	for _, ds := range dates {
		d, err := time.ParseInLocation("2006-01-02", ds, time.Local)
		if err != nil {
			continue
		}
		day := dayGoalsView{Date: ds, Goals: make([]dayGoalView, 0)}
		for _, g := range quota.GoalsOn(goals, d) {
			item := dayGoalView{Key: g.Key, Name: g.Name, Quota: g.Quota}
			if rec, ok := records[ds][g.Key]; ok {
				eff := mutualpkg.EffectiveCheckinStatus(rec.Status, d, today)
				item.Status = eff
				item.Quota = rec.Quota
				if eff == quota.CheckinPending && viewerID > 0 && rec.ApproverID.Valid && rec.ApproverID.Int64 == viewerID &&
					!today.After(mutualpkg.ApprovalLastDay(d)) {
					item.CanDecide = true
					item.CheckinID = rec.ID
					item.ResubmitCount = rec.ResubmitCount
				}
			} else {
				switch {
				case d.After(today):
					item.Status = "future"
				case d.Equal(today):
					item.Status = "todo"
				default:
					item.Status = "missed"
				}
			}
			day.Goals = append(day.Goals, item)
		}
		out = append(out, day)
	}
	return out
}

type sharedView struct {
	Title            string          `json:"title"`
	StartDate        string          `json:"startDate"`
	PeriodDays       int             `json:"periodDays"`
	CheckinDays      int             `json:"checkinDays"`
	FullDays         int             `json:"fullDays"`
	Elapsed          int             `json:"elapsed"`
	Completion       int             `json:"completionRate"`
	Unlocked         int64           `json:"unlocked"`   // 分
	Cap              int64           `json:"cap"`        // 分
	TotalQuota       int64           `json:"totalQuota"` // 分
	Earned           int64           `json:"earned"`     // 分
	Possible         int64           `json:"possible"`   // 分
	TodayEarned      int64           `json:"todayEarned"`
	TodayPending     int64           `json:"todayPending"`
	TodayPossible    int64           `json:"todayPossible"`
	Goals            []goalView      `json:"goals"`
	Status           string          `json:"status"`
	Verdict          string          `json:"verdict"`
	TotalSpent       int64           `json:"totalSpent"` // 分
	Over             int64           `json:"over"`       // 分
	Threshold        int             `json:"threshold"`
	Calendar         []quota.DayCell `json:"calendar"`
	Strict           bool            `json:"strict"`
	Deadline         string          `json:"deadline"`
	AbandonedOn      string          `json:"abandonedOn,omitempty"`
	FailedOn         string          `json:"failedOn,omitempty"`
	FailedSpent      int64           `json:"failedSpent,omitempty"`
	FailedUnlocked   int64           `json:"failedUnlocked,omitempty"`
	FailedTotalQuota int64           `json:"failedTotalQuota,omitempty"`
	FailedCeiling    int64           `json:"failedCeiling,omitempty"`
	SubmissionState  string          `json:"submissionState"`
	OwnerAccount     string          `json:"ownerAccount,omitempty"`
	OwnerName        string          `json:"ownerName,omitempty"`
	Mutual           bool            `json:"mutual,omitempty"`
	PendingApprovals int             `json:"pendingApprovals,omitempty"`
	DayGoals         []dayGoalsView  `json:"dayGoals,omitempty"`
}

// buildSharedView 汇总一份只读合约视图，匿名链接与好友监督共用。
// viewerID 为登录查看者（匿名链接为 0），仅用于标记待审批打卡是否可由其处理。
func buildSharedView(contractID, viewerID int64) (*sharedView, error) {
	var userID int64
	if err := platform.DB.QueryRow("SELECT user_id FROM contracts WHERE id = ?", contractID).Scan(&userID); err != nil {
		return nil, err
	}
	view, err := loadContractView(userID, contractID)
	if err != nil {
		return nil, err
	}

	out := &sharedView{
		Title:            view.Title,
		StartDate:        view.StartDate,
		PeriodDays:       view.PeriodDays,
		CheckinDays:      view.FullDays,
		FullDays:         view.FullDays,
		Elapsed:          view.Elapsed,
		Completion:       view.CompletionRate,
		Unlocked:         view.Unlocked,
		Cap:              view.Cap,
		TotalQuota:       view.TotalQuota,
		Earned:           view.Earned,
		Possible:         view.Possible,
		TodayEarned:      view.TodayEarned,
		TodayPending:     view.TodayPending,
		TodayPossible:    view.TodayPossible,
		Goals:            view.Goals,
		Status:           view.Status,
		Threshold:        completionThreshold,
		Calendar:         view.Calendar,
		Strict:           view.Strict,
		Deadline:         view.Deadline,
		AbandonedOn:      view.AbandonedOn,
		FailedOn:         view.FailedOn,
		FailedSpent:      view.FailedSpent,
		FailedUnlocked:   view.FailedUnlocked,
		FailedTotalQuota: view.FailedTotalQuota,
		FailedCeiling:    view.FailedCeiling,
		SubmissionState:  view.SubmissionState,
	}

	// 监督视图不再返回当前承诺资料；监督者只在通知里查看事件附带的版本快照。
	var totalSpent, unlockedAtSettle, over int64
	err = platform.DB.QueryRow(
		"SELECT total_spent, unlocked_quota, verdict FROM settlements WHERE contract_id = ?", contractID,
	).Scan(&totalSpent, &unlockedAtSettle, &out.Verdict)
	if err == nil {
		out.TotalSpent = totalSpent
		over = totalSpent - unlockedAtSettle
		if over < 0 {
			over = 0
		}
		out.Over = over
	}
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}

	goals, err := quota.LoadGoals(contractID)
	if err != nil {
		return nil, err
	}
	records, err := loadCheckinRecords(contractID)
	if err != nil {
		return nil, err
	}
	dates := make([]string, 0, len(view.Calendar))
	for _, cell := range view.Calendar {
		dates = append(dates, cell.Date)
	}
	out.DayGoals = buildDayGoalViews(dates, goals, records, viewerID, platform.TodayDate())
	return out, nil
}

// handleSharedView 供免登录监督链接访问，只读。
func HandleSharedView(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")

	var contractID int64
	err := platform.DB.QueryRow("SELECT contract_id FROM supervisors WHERE token = ?", token).Scan(&contractID)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "链接无效")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取链接失败")
		return
	}

	out, err := buildSharedView(contractID, 0)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// ---------- 好友分享 ----------

func ownsContract(userID, contractID int64) (bool, error) {
	var n int
	err := platform.DB.QueryRow(
		"SELECT COUNT(*) FROM contracts WHERE id = ? AND user_id = ?", contractID, userID,
	).Scan(&n)
	return n > 0, err
}

// handleListContractShares 返回所有好友及其是否已分享。
func HandleListContractShares(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	contractID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	owns, err := ownsContract(me, contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if !owns {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}

	var mutualPartnerID int64
	if mv, merr := loadContractMutualView(me, contractID); merr == nil && mv != nil {
		mutualPartnerID = mv.Partner.ID
	}

	rows, err := platform.DB.Query(
		`SELECT u.id, u.account, `+profile.DisplayNameExpr+`, (cs.id IS NOT NULL) AS shared
		   FROM friendships f
		   JOIN users u ON u.id = f.friend_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		   LEFT JOIN contract_shares cs ON cs.contract_id = ? AND cs.user_id = u.id
		  WHERE f.user_id = ?
		  ORDER BY u.account`, me, contractID, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取分享失败")
		return
	}
	defer rows.Close()

	out := make([]contractShareView, 0)
	for rows.Next() {
		var v contractShareView
		var shared int
		if err := rows.Scan(&v.ID, &v.Account, &v.Name, &shared); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取分享失败")
			return
		}
		v.Shared = shared == 1
		v.Mutual = v.ID == mutualPartnerID
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取分享失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

func HandleShareContract(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	contractID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req struct {
		UserID int64 `json:"userId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UserID == 0 {
		platform.WriteError(w, http.StatusBadRequest, "请选择好友")
		return
	}

	owns, err := ownsContract(me, contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "分享失败")
		return
	}
	if !owns {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	ok, err := social.AreFriends(me, req.UserID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "分享失败")
		return
	}
	if !ok {
		platform.WriteError(w, http.StatusBadRequest, "只能分享给好友")
		return
	}

	var title, status string
	var strict int
	if err := platform.DB.QueryRow(
		"SELECT title, strict, status FROM contracts WHERE id = ?", contractID,
	).Scan(&title, &strict, &status); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "分享失败")
		return
	}
	if status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能再分享")
		return
	}
	res, err := platform.DB.Exec(
		"INSERT IGNORE INTO contract_shares (contract_id, user_id) VALUES (?, ?)",
		contractID, req.UserID,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "分享失败")
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		notify.CreateNotification(
			req.UserID, "contract_shared", notify.SeverityInfo, me, contractID,
			fmt.Sprintf("%s 把「%s」分享给你", auth.CurrentAuth(r).Account, title),
		)
		if strict == 1 {
			var recipient string
			if err := platform.DB.QueryRow("SELECT account FROM users WHERE id = ?", req.UserID).Scan(&recipient); err != nil {
				recipient = "好友"
			}
			notify.NotifyRuleChange(contractID, me, auth.CurrentAuth(r).Account, title,
				fmt.Sprintf("把 %s 加入监督者", recipient), notify.SeverityInfo, 0)
		}
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func HandleUnshareContract(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	contractID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	userID, err := strconv.ParseInt(r.PathValue("userId"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}
	owns, err := ownsContract(me, contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "取消分享失败")
		return
	}
	if !owns {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}

	var title, status string
	var strict int
	if err := platform.DB.QueryRow(
		"SELECT title, strict, status FROM contracts WHERE id = ?", contractID,
	).Scan(&title, &strict, &status); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "取消分享失败")
		return
	}
	if status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能修改监督者")
		return
	}
	var removed string
	if err := platform.DB.QueryRow("SELECT account FROM users WHERE id = ?", userID).Scan(&removed); err != nil {
		removed = "好友"
	}

	res, err := platform.DB.Exec(
		"DELETE FROM contract_shares WHERE contract_id = ? AND user_id = ?",
		contractID, userID,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "取消分享失败")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if strict == 1 {
		notify.NotifySupervisorRemoved(contractID, me, auth.CurrentAuth(r).Account, title,
			userID, removed, latestPledgeImageVersion(contractID))
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func supervisedAccess(viewerID, contractID int64) (bool, bool, error) {
	var n int
	if err := platform.DB.QueryRow(
		"SELECT COUNT(*) FROM contract_shares WHERE contract_id = ? AND user_id = ?",
		contractID, viewerID,
	).Scan(&n); err != nil {
		return false, false, err
	}
	mutual, err := mutualpkg.IsMutualPartnerWithAccess(viewerID, contractID)
	if err != nil {
		return false, false, err
	}
	return n > 0, mutual, nil
}

func countPendingAssignedTo(contractID, approverID int64) (int, error) {
	var n int
	err := platform.DB.QueryRow(
		`SELECT COUNT(*) FROM checkins
		  WHERE contract_id = ? AND approver_id = ? AND status = ? AND checkin_date >= ?`,
		contractID, approverID, quota.CheckinPending, mutualpkg.PendingCutoffDate(platform.TodayDate()).Format("2006-01-02"),
	).Scan(&n)
	return n, err
}

func loadSupervisedItem(viewerID, contractID int64, today time.Time) (*supervisedItem, error) {
	var v supervisedItem
	var start time.Time
	var extended sql.NullTime
	err := platform.DB.QueryRow(
		`SELECT c.id, c.title, c.status, c.start_date, c.period_days, c.extended_due_date,
		        COALESCE(u.account, ''), `+profile.DisplayNameExpr+`
		   FROM contracts c
		   JOIN users u ON u.id = c.user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE c.id = ?`, viewerID, contractID,
	).Scan(
		&v.ID, &v.Title, &v.Status, &start, &v.PeriodDays, &extended,
		&v.OwnerAccount, &v.OwnerName,
	)
	if err != nil {
		return nil, err
	}
	endDate := start.AddDate(0, 0, v.PeriodDays-1)
	dueDate := endDate
	if extended.Valid {
		dueDate = extended.Time
	}
	v.StartDate = start.Format("2006-01-02")
	v.Deadline = dueDate.Format("2006-01-02")
	v.SubmissionState = submissionState(v.Status, endDate, dueDate, today)
	return &v, nil
}

// handleListSupervised 返回分享给我的合约，以及正在进行/今日仍有效的互相监督合约。
func HandleListSupervised(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	today := platform.TodayDate()
	cutoff := mutualpkg.PendingCutoffDate(today).Format("2006-01-02")
	todayStr := today.Format("2006-01-02")

	idSet := make(map[int64]bool)
	rows, err := platform.DB.Query("SELECT contract_id FROM contract_shares WHERE user_id = ?", me)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
		return
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
			return
		}
		idSet[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
		return
	}
	rows.Close()

	mutualSet := make(map[int64]bool)
	mrows, err := platform.DB.Query(
		`SELECT CASE WHEN ms.user_a_id = ? THEN ms.contract_b_id ELSE ms.contract_a_id END
		   FROM mutual_supervisions ms
		  WHERE (ms.user_a_id = ? OR ms.user_b_id = ?)
		    AND ms.effective_from IS NOT NULL AND ms.effective_from <= ?
		    AND (ms.status = ?
		         OR (ms.status = ? AND ms.effective_to IS NOT NULL AND ms.effective_to >= ?)
		         OR EXISTS (
		             SELECT 1 FROM checkins ck
		              WHERE ck.contract_id = CASE WHEN ms.user_a_id = ? THEN ms.contract_b_id ELSE ms.contract_a_id END
		                AND ck.approver_id = ? AND ck.status = ? AND ck.checkin_date >= ?))`,
		me, me, me, todayStr, mutualpkg.MutualStatusActive, mutualpkg.MutualStatusEnded, todayStr,
		me, me, quota.CheckinPending, cutoff,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
		return
	}
	for mrows.Next() {
		var id int64
		if err := mrows.Scan(&id); err != nil {
			mrows.Close()
			platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
			return
		}
		mutualSet[id] = true
		idSet[id] = true
	}
	if err := mrows.Err(); err != nil {
		mrows.Close()
		platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
		return
	}
	mrows.Close()

	ids := make([]int64, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] > ids[j] })

	out := make([]supervisedItem, 0, len(ids))
	for _, id := range ids {
		item, err := loadSupervisedItem(me, id, today)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取监督列表失败")
			return
		}
		if mutualSet[id] {
			item.Mutual = true
			item.PendingApprovals, _ = countPendingAssignedTo(id, me)
		}
		out = append(out, *item)
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// handleSupervisedView 返回好友分享或互相监督伙伴的合约详情，需要登录且有访问权。
func HandleSupervisedView(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	contractID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	var ownerAccount, ownerName string
	err = platform.DB.QueryRow(
		`SELECT COALESCE(u.account, ''), `+profile.DisplayNameExpr+`
		   FROM contracts c
		   JOIN users u ON u.id = c.user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE c.id = ?`, me, contractID,
	).Scan(&ownerAccount, &ownerName)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在或未分享给你")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	shared, mutual, err := supervisedAccess(me, contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if !shared && !mutual {
		platform.WriteError(w, http.StatusNotFound, "合约不存在或未分享给你")
		return
	}

	out, err := buildSharedView(contractID, me)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	out.OwnerAccount = ownerAccount
	out.OwnerName = ownerName
	out.Mutual = mutual
	if mutual {
		out.PendingApprovals, _ = countPendingAssignedTo(contractID, me)
	}
	platform.WriteJSON(w, http.StatusOK, out)
}
