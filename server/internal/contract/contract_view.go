package contract

import (
	"database/sql"
	"time"

	mutualpkg "checkin/internal/mutual"
	"checkin/internal/platform"
	"checkin/internal/profile"
	"checkin/internal/quota"
)

// ---------- 合约视图 ----------

type contractRow struct {
	ID               int64  `json:"id"`
	Title            string `json:"title"`
	PeriodDays       int    `json:"periodDays"`
	StartDate        string `json:"startDate"`
	InitialQuota     int64  `json:"initialQuota"` // 分
	Status           string `json:"status"`
	Strict           bool   `json:"strict"`
	Deadline         string `json:"deadline"`
	ExtensionUsed    bool   `json:"extensionUsed"`
	AbandonedOn      string `json:"abandonedOn,omitempty"`
	FailedOn         string `json:"failedOn,omitempty"`
	FailedSpent      int64  `json:"failedSpent,omitempty"`
	FailedUnlocked   int64  `json:"failedUnlocked,omitempty"`
	FailedTotalQuota int64  `json:"failedTotalQuota,omitempty"`
	FailedCeiling    int64  `json:"failedCeiling,omitempty"`
	Settled          bool   `json:"settled,omitempty"`
	Verdict          string `json:"verdict,omitempty"`
	SubmissionState  string `json:"submissionState"`
}

// goalView 是目标在「今天」和「明天」两个时点的状态。
// 次日生效的改动必须能被看见，否则用户既看不到新增目标，也无法再修改它。
type goalView struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	DailyQuota   int64  `json:"dailyQuota"`            // 今天生效的额度；今天未生效则为 0
	ActiveToday  bool   `json:"activeToday"`           // 今天是否要求完成
	CheckedToday bool   `json:"checkedToday"`          // 今天是否已生效（approved）
	TodayStatus  string `json:"todayStatus,omitempty"` // approved / pending / rejected / expired
	DoneDays     int    `json:"doneDays"`
	PastDays     int    `json:"pastDays"`
	PendingFrom  string `json:"pendingFrom,omitempty"`  // 明天起生效的日期
	PendingQuota int64  `json:"pendingQuota,omitempty"` // 明天起生效的额度
	EndsToday    bool   `json:"endsToday"`              // 今天仍需完成，明天起不再要求
}

type supervisorView struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
}

type contractMutualView struct {
	ID            int64                    `json:"id"`
	Status        string                   `json:"status"`
	Partner       mutualpkg.MutualUserView `json:"partner"`
	EffectiveFrom string                   `json:"effectiveFrom,omitempty"`
	EffectiveTo   string                   `json:"effectiveTo,omitempty"`
}

type contractView struct {
	contractRow
	TotalQuota     int64               `json:"totalQuota"`  // B，分
	DailyUnlock    int64               `json:"dailyUnlock"` // 今天的每日解锁，分
	Unlocked       int64               `json:"unlocked"`    // 分
	Cap            int64               `json:"cap"`         // 分，等于 TotalQuota
	Lost           int64               `json:"lost"`        // 分
	Earned         int64               `json:"earned"`      // 分，已过完整天数赚到
	Possible       int64               `json:"possible"`    // 分，同期应赚到
	CompletionRate int                 `json:"completionRate"`
	FullDays       int                 `json:"fullDays"`
	Elapsed        int                 `json:"elapsed"`
	FinishedDays   int                 `json:"finishedDays"`
	TodayEarned    int64               `json:"todayEarned"`
	TodayPending   int64               `json:"todayPending"`
	TodayPossible  int64               `json:"todayPossible"`
	PendingCount   int                 `json:"pendingCount"`
	LedgerTotal    int64               `json:"ledgerTotal"`  // 手记支出合计，分；只对所有者展示
	FinalCeiling   int64               `json:"finalCeiling"` // 最终可解锁上限 B − 断签损失
	Goals          []goalView          `json:"goals"`
	Calendar       []quota.DayCell     `json:"calendar"`
	Pledge         *pledgeView         `json:"pledge,omitempty"`
	Supervisors    []supervisorView    `json:"supervisors"` // 当前监督者名单，只对所有者展示
	Mutual         *contractMutualView `json:"mutual,omitempty"`
}

// loadContractSupervisors 读取合约当前的监督者，按分享先后排序；不依赖好友关系是否仍存在。
func loadContractSupervisors(viewerID, contractID int64) ([]supervisorView, error) {
	rows, err := platform.DB.Query(
		`SELECT cs.user_id, COALESCE(u.account, ''), `+profile.DisplayNameExpr+`
		   FROM contract_shares cs
		   LEFT JOIN users u ON u.id = cs.user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE cs.contract_id = ?
		  ORDER BY cs.id`, viewerID, contractID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]supervisorView, 0)
	for rows.Next() {
		var v supervisorView
		if err := rows.Scan(&v.ID, &v.Account, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// checkinRecord 是带审批状态的打卡行，供视图展示待确认/已拒绝/已失效。
type checkinRecord struct {
	ID             int64
	GoalKey        string
	CheckinDate    time.Time
	Quota          int64
	Status         string
	ApproverID     sql.NullInt64
	SubmittedAt    sql.NullString
	DecidedAt      sql.NullString
	DecidedBy      sql.NullInt64
	ResubmitCount  int
	ReminderSentAt sql.NullString
}

// loadCheckinRecords 读取合约全部打卡（含所有审批状态）；时间列用 DATE_FORMAT 避免时区误转。
func loadCheckinRecords(contractID int64) (map[string]map[string]checkinRecord, error) {
	rows, err := platform.DB.Query(
		`SELECT id, goal_key, checkin_date, quota, status, approver_id,
		        DATE_FORMAT(submitted_at, '%Y-%m-%d %H:%i:%s'),
		        DATE_FORMAT(decided_at, '%Y-%m-%d %H:%i:%s'),
		        decided_by, resubmit_count,
		        DATE_FORMAT(reminder_sent_at, '%Y-%m-%d %H:%i:%s')
		   FROM checkins WHERE contract_id = ? ORDER BY id`, contractID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]map[string]checkinRecord)
	for rows.Next() {
		var rec checkinRecord
		if err := rows.Scan(
			&rec.ID, &rec.GoalKey, &rec.CheckinDate, &rec.Quota, &rec.Status, &rec.ApproverID,
			&rec.SubmittedAt, &rec.DecidedAt, &rec.DecidedBy, &rec.ResubmitCount, &rec.ReminderSentAt,
		); err != nil {
			return nil, err
		}
		ds := rec.CheckinDate.Format("2006-01-02")
		if out[ds] == nil {
			out[ds] = make(map[string]checkinRecord)
		}
		out[ds][rec.GoalKey] = rec
	}
	return out, rows.Err()
}

// approvedCheckinsFromRecords 只保留 approved 打卡，供 computeStats 计算已解锁与完成率。
func approvedCheckinsFromRecords(records map[string]map[string]checkinRecord) map[string]quota.DayCheckins {
	out := make(map[string]quota.DayCheckins)
	for ds, byGoal := range records {
		for key, rec := range byGoal {
			if rec.Status != quota.CheckinApproved {
				continue
			}
			if out[ds] == nil {
				out[ds] = quota.DayCheckins{}
			}
			out[ds][key] = rec.Quota
		}
	}
	return out
}

// pendingSummary 汇总仍有效的待确认打卡：按天金额、今日待确认金额、条数，以及今日各目标的有效状态。
func pendingSummary(records map[string]map[string]checkinRecord, today time.Time) (map[string]int64, int64, int, map[string]string) {
	pendingByDay := make(map[string]int64)
	todayStr := today.Format("2006-01-02")
	todayStatus := make(map[string]string)
	var todayPending int64
	pendingCount := 0
	for ds, byGoal := range records {
		for key, rec := range byGoal {
			eff := mutualpkg.EffectiveCheckinStatus(rec.Status, rec.CheckinDate, today)
			if eff == quota.CheckinPending {
				pendingByDay[ds] += rec.Quota
				pendingCount++
				if ds == todayStr {
					todayPending += rec.Quota
				}
			}
			if ds == todayStr {
				todayStatus[key] = eff
			}
		}
	}
	return pendingByDay, todayPending, pendingCount, todayStatus
}

// applyPendingToCalendar 把待确认金额写进日历格；有待确认时不再标成已断签。
func applyPendingToCalendar(cells []quota.DayCell, pendingByDay map[string]int64) {
	for i := range cells {
		if p := pendingByDay[cells[i].Date]; p > 0 {
			cells[i].Pending = p
			if cells[i].Missed {
				cells[i].Missed = false
			}
		}
	}
}

// loadContractMutualView 返回当前合约正在进行或今日仍有效的互相监督关系。
func loadContractMutualView(viewerID, contractID int64) (*contractMutualView, error) {
	today := platform.TodayDate().Format("2006-01-02")
	var r mutualpkg.MutualRelation
	err := platform.DB.QueryRow(
		`SELECT `+mutualpkg.MutualSelect+`
		   FROM mutual_supervisions
		  WHERE (contract_a_id = ? OR contract_b_id = ?)
		    AND (status = ? OR (status = ? AND effective_to IS NOT NULL AND effective_to >= ?))
		  ORDER BY id DESC LIMIT 1`,
		contractID, contractID, mutualpkg.MutualStatusActive, mutualpkg.MutualStatusEnded, today,
	).Scan(
		&r.ID, &r.ContractAID, &r.ContractBID, &r.UserAID, &r.UserBID, &r.Status, &r.InvitedBy,
		&r.EffectiveFrom, &r.EffectiveTo, &r.CreatedAt, &r.AcceptedAt, &r.EndedAt, &r.EndedBy, &r.EndReason,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	partnerID := r.UserBID
	if contractID == r.ContractBID {
		partnerID = r.UserAID
	}
	partner, err := mutualpkg.LoadMutualUserView(viewerID, partnerID)
	if err != nil {
		return nil, err
	}
	v := &contractMutualView{ID: r.ID, Status: r.Status, Partner: partner}
	if r.EffectiveFrom.Valid {
		v.EffectiveFrom = r.EffectiveFrom.Time.Format("2006-01-02")
	}
	if r.EffectiveTo.Valid {
		v.EffectiveTo = r.EffectiveTo.Time.Format("2006-01-02")
	}
	return v, nil
}

// buildGoalViews 汇总每个目标今天与明天的状态。按 goal_key 去重，只展示今天或明天仍生效的目标。
func buildGoalViews(goals []quota.GoalVersion, checkins map[string]quota.DayCheckins,
	st quota.ContractStats, ref, endDate, today time.Time, todayStatus map[string]string) []goalView {

	next := ref.AddDate(0, 0, 1)
	nextValid := !next.After(endDate)

	type agg struct {
		last  *quota.GoalVersion
		today *quota.GoalVersion
		next  *quota.GoalVersion
	}
	order := make([]string, 0, len(goals))
	byKey := make(map[string]*agg, len(goals))
	for i := range goals {
		g := &goals[i]
		a := byKey[g.Key]
		if a == nil {
			a = &agg{}
			byKey[g.Key] = a
			order = append(order, g.Key)
		}
		a.last = g
		if g.Covers(ref) {
			a.today = g
		}
		if nextValid && g.Covers(next) {
			a.next = g
		}
	}

	list := make([]goalView, 0, len(order))
	for _, key := range order {
		a := byKey[key]
		if a.today == nil && a.next == nil {
			continue // 已经结束的目标不再展示
		}
		v := goalView{
			Key:      key,
			Name:     a.last.Name,
			DoneDays: st.GoalDone[key],
			PastDays: st.GoalPast[key],
		}
		if a.today != nil {
			v.ActiveToday = true
			v.DailyQuota = a.today.Quota
			v.TodayStatus = todayStatus[key]
			v.CheckedToday = v.TodayStatus == quota.CheckinApproved
		}
		switch {
		case a.today == nil:
			// 新增的目标，明天起生效
			v.PendingFrom = next.Format("2006-01-02")
			v.PendingQuota = a.next.Quota
		case a.next == nil && nextValid:
			// 明天不再生效：今天仍要完成
			v.EndsToday = true
		case a.next != nil && a.next.ID != a.today.ID:
			// 明天换了一条版本：额度变了
			v.PendingFrom = next.Format("2006-01-02")
			v.PendingQuota = a.next.Quota
		}
		list = append(list, v)
	}
	return list
}

func loadContractView(userID, contractID int64) (*contractView, error) {
	var c contractRow
	var start time.Time
	var strict int
	var extended, abandoned, failedOn sql.NullTime
	var verdict sql.NullString
	var failedSpent, failedUnlocked, failedTotalQuota, failedCeiling sql.NullInt64
	err := platform.DB.QueryRow(
		`SELECT c.id, c.title, c.period_days, c.start_date, c.initial_quota,
		        c.status, c.strict, c.extended_due_date, c.abandoned_on,
		        c.failed_on, c.failed_spent, c.failed_unlocked, c.failed_total_quota, c.failed_ceiling,
		        s.verdict
		   FROM contracts c
		   LEFT JOIN settlements s ON s.contract_id = c.id
		  WHERE c.id = ? AND c.user_id = ?`, contractID, userID,
	).Scan(&c.ID, &c.Title, &c.PeriodDays, &start, &c.InitialQuota, &c.Status,
		&strict, &extended, &abandoned,
		&failedOn, &failedSpent, &failedUnlocked, &failedTotalQuota, &failedCeiling,
		&verdict)
	if err != nil {
		return nil, err
	}
	c.StartDate = start.Format("2006-01-02")
	c.Strict = strict == 1
	c.ExtensionUsed = extended.Valid
	c.Settled = verdict.Valid
	c.Verdict = verdict.String
	if failedOn.Valid {
		c.FailedOn = failedOn.Time.Format("2006-01-02")
		c.FailedSpent = failedSpent.Int64
		c.FailedUnlocked = failedUnlocked.Int64
		c.FailedTotalQuota = failedTotalQuota.Int64
		c.FailedCeiling = failedCeiling.Int64
	}

	// 和平退出后，合约的有效周期截到退出日；未来天数不再计入额度与完成率。
	endDate := start.AddDate(0, 0, c.PeriodDays-1)
	if abandoned.Valid {
		c.AbandonedOn = abandoned.Time.Format("2006-01-02")
		if c.Status == "abandoned" && abandoned.Time.Before(endDate) {
			endDate = abandoned.Time
		}
	}
	dueDate := endDate
	if extended.Valid && !abandoned.Valid {
		dueDate = extended.Time
	}
	c.Deadline = dueDate.Format("2006-01-02")
	c.SubmissionState = submissionState(c.Status, endDate, dueDate, platform.TodayDate())

	goals, err := quota.LoadGoals(contractID)
	if err != nil {
		return nil, err
	}
	records, err := loadCheckinRecords(contractID)
	if err != nil {
		return nil, err
	}
	checkins := approvedCheckinsFromRecords(records)
	today := platform.TodayDate()
	pendingByDay, todayPending, pendingCount, todayStatus := pendingSummary(records, today)
	st := quota.ComputeStats(start, endDate, c.InitialQuota, goals, checkins, today)
	applyPendingToCalendar(st.Calendar, pendingByDay)

	ledger, err := ledgerTotal(contractID)
	if err != nil {
		return nil, err
	}
	// 最终可解锁上限 = 合约总额度 − 已经断签损失的部分。
	// 中途用它判断「之后全勤还能不能追回」；期末它会自然等于已解锁。
	ceiling := st.TotalQuota - st.Lost
	unlocked := st.Unlocked
	lost := st.Lost
	if c.Status == "failed" && failedOn.Valid {
		// 认输后财务口径冻结：打卡继续，但已解锁、断签损失与上限都不再变化。
		unlocked = failedUnlocked.Int64
		ceiling = failedCeiling.Int64
		lost = st.TotalQuota - ceiling
	}

	// 目标列表跟着「参考日」走：未开始时看首日，结束后看末日，便于翻历史。
	ref := today
	if ref.Before(start) {
		ref = start
	}
	if ref.After(endDate) {
		ref = endDate
	}
	list := buildGoalViews(goals, checkins, st, ref, endDate, today, todayStatus)

	pledge, err := loadLatestPledge(contractID)
	if err != nil {
		return nil, err
	}
	supervisors, err := loadContractSupervisors(userID, contractID)
	if err != nil {
		return nil, err
	}
	mutual, err := loadContractMutualView(userID, contractID)
	if err != nil {
		return nil, err
	}

	return &contractView{
		contractRow:    c,
		TotalQuota:     st.TotalQuota,
		DailyUnlock:    st.DailyUnlock,
		Unlocked:       unlocked,
		Cap:            st.TotalQuota,
		Lost:           lost,
		Earned:         st.EarnedSum,
		Possible:       st.PossibleSum,
		CompletionRate: st.CompletionRate,
		FullDays:       st.FullDays,
		Elapsed:        st.Elapsed,
		FinishedDays:   st.FinishedDays,
		TodayEarned:    st.TodayEarned,
		TodayPending:   todayPending,
		TodayPossible:  st.TodayPossible,
		PendingCount:   pendingCount,
		LedgerTotal:    ledger,
		FinalCeiling:   ceiling,
		Pledge:         pledgeViewOf(pledge),
		Goals:          list,
		Calendar:       st.Calendar,
		Supervisors:    supervisors,
		Mutual:         mutual,
	}, nil
}
