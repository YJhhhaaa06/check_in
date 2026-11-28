package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// completionThreshold 完成率低于该值（百分比）即视为违约。
const completionThreshold = 60

// maxPeriodDays 是单个合约的周期上限：再长就看不到对账反馈了。
const maxPeriodDays = 90

const maxGoals = 12

// ---------- 通用 ----------

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func todayDate() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

// ---------- 合约视图 ----------

type contractRow struct {
	ID              int64  `json:"id"`
	Title           string `json:"title"`
	PeriodDays      int    `json:"periodDays"`
	StartDate       string `json:"startDate"`
	InitialQuota    int64  `json:"initialQuota"` // 分
	Status          string `json:"status"`
	Strict          bool   `json:"strict"`
	Deadline        string `json:"deadline"`
	ExtensionUsed   bool   `json:"extensionUsed"`
	SubmissionState string `json:"submissionState"`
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

type contractView struct {
	contractRow
	TotalQuota     int64      `json:"totalQuota"`  // B，分
	DailyUnlock    int64      `json:"dailyUnlock"` // 今天的每日解锁，分
	Unlocked       int64      `json:"unlocked"`    // 分
	Cap            int64      `json:"cap"`         // 分，等于 TotalQuota
	Lost           int64      `json:"lost"`        // 分
	Earned         int64      `json:"earned"`      // 分，已过完整天数赚到
	Possible       int64      `json:"possible"`    // 分，同期应赚到
	CompletionRate int        `json:"completionRate"`
	FullDays       int        `json:"fullDays"`
	Elapsed        int        `json:"elapsed"`
	FinishedDays   int        `json:"finishedDays"`
	TodayEarned    int64      `json:"todayEarned"`
	TodayPossible  int64      `json:"todayPossible"`
	Goals          []goalView `json:"goals"`
	Calendar       []dayCell  `json:"calendar"`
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
	var extended sql.NullTime
	err := db.QueryRow(
		`SELECT id, title, period_days, start_date, initial_quota,
		        status, strict, extended_due_date
		   FROM contracts WHERE id = ? AND user_id = ?`, contractID, userID,
	).Scan(&c.ID, &c.Title, &c.PeriodDays, &start, &c.InitialQuota, &c.Status, &strict, &extended)
	if err != nil {
		return nil, err
	}
	c.StartDate = start.Format("2006-01-02")
	c.Strict = strict == 1
	c.ExtensionUsed = extended.Valid

	endDate := start.AddDate(0, 0, c.PeriodDays-1)
	dueDate := endDate
	if extended.Valid {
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

	// 目标列表跟着「参考日」走：未开始时看首日，结束后看末日，便于翻历史。
	ref := today
	if ref.Before(start) {
		ref = start
	}
	if ref.After(endDate) {
		ref = endDate
	}
	list := buildGoalViews(goals, checkins, st, ref, endDate, today)

	return &contractView{
		contractRow:    c,
		TotalQuota:     st.TotalQuota,
		DailyUnlock:    st.DailyUnlock,
		Unlocked:       st.Unlocked,
		Cap:            st.TotalQuota,
		Lost:           st.Lost,
		Earned:         st.EarnedSum,
		Possible:       st.PossibleSum,
		CompletionRate: st.CompletionRate,
		FullDays:       st.FullDays,
		Elapsed:        st.Elapsed,
		FinishedDays:   st.FinishedDays,
		TodayEarned:    st.TodayEarned,
		TodayPossible:  st.TodayPossible,
		Goals:          list,
		Calendar:       st.Calendar,
	}, nil
}

// ---------- 目标输入 ----------

type goalInput struct {
	Name       string `json:"name"`
	DailyQuota int64  `json:"dailyQuota"` // 分
}

func buildGoals(in []goalInput, from time.Time) (string, []goalVersion) {
	if len(in) == 0 {
		return "至少要有一个目标", nil
	}
	if len(in) > maxGoals {
		return fmt.Sprintf("一个合约最多 %d 个目标", maxGoals), nil
	}
	out := make([]goalVersion, 0, len(in))
	for _, g := range in {
		name := strings.TrimSpace(g.Name)
		if name == "" {
			return "目标名不能为空", nil
		}
		if len([]rune(name)) > 64 {
			return "目标名不能超过 64 字", nil
		}
		if g.DailyQuota <= 0 {
			return "每个目标的每日额度必须大于 0", nil
		}
		out = append(out, goalVersion{Key: newGoalKey(), Name: name, Quota: g.DailyQuota, From: from})
	}
	return "", out
}

func insertGoalVersions(contractID int64, goals []goalVersion) error {
	for _, g := range goals {
		if _, err := db.Exec(
			`INSERT INTO contract_goals
			        (contract_id, goal_key, name, daily_quota, effective_from, effective_to)
			 VALUES (?, ?, ?, ?, ?, NULL)`,
			contractID, g.Key, g.Name, g.Quota, g.From.Format("2006-01-02"),
		); err != nil {
			return err
		}
	}
	return nil
}

// overlapContract 保证同一时间只有一个合约：周期不能与任何现有合约重叠。
func overlapContract(userID int64, start, end time.Time) (string, error) {
	var title string
	var s time.Time
	var n int
	err := db.QueryRow(
		`SELECT title, start_date, period_days FROM contracts
		  WHERE user_id = ? AND status <> 'archived'
		    AND start_date <= ?
		    AND DATE_ADD(start_date, INTERVAL period_days - 1 DAY) >= ?
		  LIMIT 1`,
		userID, end.Format("2006-01-02"), start.Format("2006-01-02"),
	).Scan(&title, &s, &n)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("同一时间只能有一个合约，「%s」占着 %s 起 %d 天",
		title, s.Format("2006-01-02"), n), nil
}

// ---------- 合约接口 ----------

func handleCreateContract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title        string      `json:"title"`
		InitialQuota int64       `json:"initialQuota"` // 分
		PeriodDays   int         `json:"periodDays"`
		StartDate    string      `json:"startDate"`
		Strict       bool        `json:"strict"`
		Goals        []goalInput `json:"goals"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	title := strings.TrimSpace(req.Title)
	if title == "" || len([]rune(title)) > 128 {
		writeError(w, http.StatusBadRequest, "合约名不能为空，且不超过 128 字")
		return
	}
	if req.InitialQuota < 0 {
		writeError(w, http.StatusBadRequest, "初始额度不能为负数")
		return
	}
	if req.PeriodDays < 1 || req.PeriodDays > maxPeriodDays {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("周期天数需在 1–%d 之间", maxPeriodDays))
		return
	}
	start, err := time.ParseInLocation("2006-01-02", req.StartDate, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "起始日期格式应为 YYYY-MM-DD")
		return
	}
	if start.Before(todayDate()) {
		writeError(w, http.StatusBadRequest, "起始日不能早于今天")
		return
	}
	msg, goals := buildGoals(req.Goals, start)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	end := start.AddDate(0, 0, req.PeriodDays-1)
	me := currentUser(r)

	if msg, err := overlapContract(me, start, end); err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg, err := budgetCheck(me, 0, req.InitialQuota, start, end, nil, goals); err != nil {
		writeError(w, http.StatusInternalServerError, "读取预算失败")
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	res, err := db.Exec(
		`INSERT INTO contracts (user_id, title, period_days, start_date, initial_quota, strict)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		me, title, req.PeriodDays, start.Format("2006-01-02"), req.InitialQuota, req.Strict,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建合约失败")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建合约失败")
		return
	}
	if err := insertGoalVersions(id, goals); err != nil {
		writeError(w, http.StatusInternalServerError, "创建目标失败")
		return
	}

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func handleListContracts(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(
		"SELECT id FROM contracts WHERE user_id = ? AND status <> 'archived' "+
			"ORDER BY start_date DESC, id DESC",
		currentUser(r),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "读取合约失败")
			return
		}
		ids = append(ids, id)
	}
	rows.Close()

	views := make([]*contractView, 0, len(ids))
	for _, id := range ids {
		v, err := loadContractView(currentUser(r), id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取合约失败")
			return
		}
		views = append(views, v)
	}
	writeJSON(w, http.StatusOK, views)
}

func handleGetContract(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	v, err := loadContractView(currentUser(r), id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// activeContractPeriod 确认合约属于当前用户、可打卡，并返回周期。
func activeContractPeriod(userID, contractID int64) (time.Time, time.Time, int, string, error) {
	var start time.Time
	var days int
	var status string
	err := db.QueryRow(
		"SELECT start_date, period_days, status FROM contracts WHERE id = ? AND user_id = ?",
		contractID, userID,
	).Scan(&start, &days, &status)
	if err == sql.ErrNoRows {
		return time.Time{}, time.Time{}, http.StatusNotFound, "合约不存在", nil
	}
	if err != nil {
		return time.Time{}, time.Time{}, 0, "", err
	}
	end := start.AddDate(0, 0, days-1)
	if status != "active" {
		return start, end, http.StatusConflict, "合约已结束，无法打卡", nil
	}
	today := todayDate()
	if today.Before(start) {
		return start, end, http.StatusBadRequest, "合约还没开始", nil
	}
	if today.After(end) {
		return start, end, http.StatusBadRequest, "今天不在合约周期内，无法打卡", nil
	}
	return start, end, 0, "", nil
}

// handleCheckin 只接受「今天」，这是「不能补卡」的落地点。
// 一次可以勾多个目标，已勾过的会被忽略，方便「全部完成」。
func handleCheckin(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req struct {
		GoalKeys []string `json:"goalKeys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(req.GoalKeys) == 0 {
		writeError(w, http.StatusBadRequest, "请选择要打卡的目标")
		return
	}

	if _, _, status, msg, err := activeContractPeriod(me, id); err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	} else if msg != "" {
		writeError(w, status, msg)
		return
	}

	goals, err := loadGoals(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取目标失败")
		return
	}
	today := todayDate()
	quota := make(map[string]int64)
	for _, g := range goalsOn(goals, today) {
		quota[g.Key] = g.Quota
	}

	for _, key := range req.GoalKeys {
		q, ok := quota[key]
		if !ok {
			continue
		}
		if _, err := db.Exec(
			`INSERT IGNORE INTO checkins (contract_id, goal_key, checkin_date, quota)
			 VALUES (?, ?, ?, ?)`,
			id, key, today.Format("2006-01-02"), q,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "打卡失败")
			return
		}
	}

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleCancelCheckin 允许撤销今天的勾选，历史日期永远不可改。
func handleCancelCheckin(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	key := r.PathValue("key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "目标无效")
		return
	}

	if _, _, status, msg, err := activeContractPeriod(me, id); err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	} else if msg != "" {
		writeError(w, status, msg)
		return
	}

	if _, err := db.Exec(
		"DELETE FROM checkins WHERE contract_id = ? AND goal_key = ? AND checkin_date = ?",
		id, key, todayDate().Format("2006-01-02"),
	); err != nil {
		writeError(w, http.StatusInternalServerError, "撤销打卡失败")
		return
	}

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// ---------- 对账 ----------

type settlementResult struct {
	TotalSpent     int64  `json:"totalSpent"` // 分
	Unlocked       int64  `json:"unlocked"`   // 分
	Over           int64  `json:"over"`       // 分
	Earned         int64  `json:"earned"`     // 分，已过完整天数赚到的额度
	Possible       int64  `json:"possible"`   // 分，同期应赚到的额度
	CompletionRate int    `json:"completionRate"`
	FullDays       int    `json:"fullDays"`
	Elapsed        int    `json:"elapsed"`
	Verdict        string `json:"verdict"`
	Threshold      int    `json:"threshold"`
}

// handleSettlement 接收客户端聚合后的日总额，做合约级对账。
// 明细不出浏览器：这里只拿到「每天花了多少」。
func handleSettlement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	var req struct {
		DailyTotals []struct {
			Date   string `json:"date"`
			Amount int64  `json:"amount"` // 分
		} `json:"dailyTotals"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	view, err := loadContractView(currentUser(r), id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	start, err := time.ParseInLocation("2006-01-02", view.StartDate, time.Local)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "合约起始日异常")
		return
	}
	end := start.AddDate(0, 0, view.PeriodDays-1)

	// 只统计合约周期内的支出
	var total int64
	for _, d := range req.DailyTotals {
		day, perr := time.ParseInLocation("2006-01-02", d.Date, time.Local)
		if perr != nil || d.Amount <= 0 {
			continue
		}
		if day.Before(start) || day.After(end) {
			continue
		}
		total += d.Amount
	}

	completion := view.CompletionRate
	overspent := total > view.Unlocked
	lowCompletion := completion < completionThreshold

	verdict := "pass"
	switch {
	case overspent && lowCompletion:
		verdict = "both"
	case overspent:
		verdict = "overspend"
	case lowCompletion:
		verdict = "low_completion"
	}

	over := total - view.Unlocked
	if over < 0 {
		over = 0
	}

	var prevTotal int64
	var prevVerdict string
	prevErr := db.QueryRow(
		"SELECT total_spent, verdict FROM settlements WHERE contract_id = ?", id,
	).Scan(&prevTotal, &prevVerdict)
	if prevErr != nil && prevErr != sql.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "读取结算失败")
		return
	}

	if _, err := db.Exec(
		`INSERT INTO settlements (contract_id, total_spent, unlocked_quota, completion_rate, verdict)
		 VALUES (?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE
		   total_spent = VALUES(total_spent),
		   unlocked_quota = VALUES(unlocked_quota),
		   completion_rate = VALUES(completion_rate),
		   verdict = VALUES(verdict),
		   created_at = CURRENT_TIMESTAMP`,
		id, total, view.Unlocked, completion, verdict,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "写入结算失败")
		return
	}

	if _, err := db.Exec("UPDATE contracts SET status = 'settled' WHERE id = ?", id); err != nil {
		writeError(w, http.StatusInternalServerError, "更新合约状态失败")
		return
	}

	if prevErr == sql.ErrNoRows || prevTotal != total || prevVerdict != verdict {
		notifySupervisors(id, currentUser(r), currentAuth(r).Account, view.Title, total, verdict)
	}

	writeJSON(w, http.StatusOK, settlementResult{
		TotalSpent:     total,
		Unlocked:       view.Unlocked,
		Over:           over,
		Earned:         view.Earned,
		Possible:       view.Possible,
		CompletionRate: completion,
		FullDays:       view.FullDays,
		Elapsed:        view.Elapsed,
		Verdict:        verdict,
		Threshold:      completionThreshold,
	})
}

// handleGetSettlement 读取最近一次对账结果。
func handleGetSettlement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	view, err := loadContractView(currentUser(r), id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	s := settlementResult{
		Elapsed:   view.Elapsed,
		FullDays:  view.FullDays,
		Earned:    view.Earned,
		Possible:  view.Possible,
		Threshold: completionThreshold,
	}
	err = db.QueryRow(
		`SELECT total_spent, unlocked_quota, completion_rate, verdict
		   FROM settlements WHERE contract_id = ?`, id,
	).Scan(&s.TotalSpent, &s.Unlocked, &s.CompletionRate, &s.Verdict)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "尚未对账")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取结算失败")
		return
	}

	s.Over = s.TotalSpent - s.Unlocked
	if s.Over < 0 {
		s.Over = 0
	}
	writeJSON(w, http.StatusOK, s)
}
