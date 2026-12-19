package main

import (
	"database/sql"
	"time"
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
	DailyQuota   int64  `json:"dailyQuota"`   // 今天生效的额度；今天未生效则为 0
	ActiveToday  bool   `json:"activeToday"`  // 今天是否要求完成
	CheckedToday bool   `json:"checkedToday"` // 今天是否已勾选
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

type contractView struct {
	contractRow
	TotalQuota     int64            `json:"totalQuota"`  // B，分
	DailyUnlock    int64            `json:"dailyUnlock"` // 今天的每日解锁，分
	Unlocked       int64            `json:"unlocked"`    // 分
	Cap            int64            `json:"cap"`         // 分，等于 TotalQuota
	Lost           int64            `json:"lost"`        // 分
	Earned         int64            `json:"earned"`      // 分，已过完整天数赚到
	Possible       int64            `json:"possible"`    // 分，同期应赚到
	CompletionRate int              `json:"completionRate"`
	FullDays       int              `json:"fullDays"`
	Elapsed        int              `json:"elapsed"`
	FinishedDays   int              `json:"finishedDays"`
	TodayEarned    int64            `json:"todayEarned"`
	TodayPossible  int64            `json:"todayPossible"`
	LedgerTotal    int64            `json:"ledgerTotal"`  // 手记支出合计，分；只对所有者展示
	FinalCeiling   int64            `json:"finalCeiling"` // 最终可解锁上限 B − 断签损失
	Goals          []goalView       `json:"goals"`
	Calendar       []dayCell        `json:"calendar"`
	Pledge         *pledgeView      `json:"pledge,omitempty"`
	Supervisors    []supervisorView `json:"supervisors"` // 当前监督者名单，只对所有者展示
}

// loadContractSupervisors 读取合约当前的监督者，按分享先后排序；不依赖好友关系是否仍存在。
func loadContractSupervisors(viewerID, contractID int64) ([]supervisorView, error) {
	rows, err := db.Query(
		`SELECT cs.user_id, COALESCE(u.account, ''), `+displayNameExpr+`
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

// buildGoalViews 汇总每个目标今天与明天的状态。按 goal_key 去重，只展示今天或明天仍生效的目标。
func buildGoalViews(goals []goalVersion, checkins map[string]dayCheckins,
	st contractStats, ref, endDate, today time.Time) []goalView {

	next := ref.AddDate(0, 0, 1)
	nextValid := !next.After(endDate)
	todayKey := today.Format("2006-01-02")

	type agg struct {
		last  *goalVersion
		today *goalVersion
		next  *goalVersion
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
		if g.covers(ref) {
			a.today = g
		}
		if nextValid && g.covers(next) {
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
			v.CheckedToday = checkins[todayKey][key] > 0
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
	err := db.QueryRow(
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
	c.SubmissionState = submissionState(c.Status, endDate, dueDate, todayDate())

	goals, err := loadGoals(contractID)
	if err != nil {
		return nil, err
	}
	checkins, err := loadCheckins(contractID)
	if err != nil {
		return nil, err
	}

	today := todayDate()
	st := computeStats(start, endDate, c.InitialQuota, goals, checkins, today)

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
	list := buildGoalViews(goals, checkins, st, ref, endDate, today)

	pledge, err := loadLatestPledge(contractID)
	if err != nil {
		return nil, err
	}
	supervisors, err := loadContractSupervisors(userID, contractID)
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
		TodayPossible:  st.TodayPossible,
		LedgerTotal:    ledger,
		FinalCeiling:   ceiling,
		Pledge:         pledgeViewOf(pledge),
		Goals:          list,
		Calendar:       st.Calendar,
		Supervisors:    supervisors,
	}, nil
}
