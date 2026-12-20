package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"checkin/internal/auth"
	"checkin/internal/mutual"
	"checkin/internal/notify"
	"checkin/internal/platform"
	"checkin/internal/quota"
)

type contractRule struct {
	ID            int64
	UserID        int64
	Title         string
	InitialQuota  int64
	PeriodDays    int
	StartDate     time.Time
	Status        string
	Strict        bool
	ExtendedUntil sql.NullTime
	AbandonedOn   sql.NullTime
}

func loadContractRule(userID, contractID int64) (*contractRule, error) {
	var c contractRule
	var strict int
	err := platform.DB.QueryRow(
		`SELECT id, user_id, title, initial_quota, period_days, start_date,
		        status, strict, extended_due_date, abandoned_on
		   FROM contracts WHERE id = ? AND user_id = ?`, contractID, userID,
	).Scan(
		&c.ID, &c.UserID, &c.Title, &c.InitialQuota, &c.PeriodDays,
		&c.StartDate, &c.Status, &strict, &c.ExtendedUntil, &c.AbandonedOn,
	)
	if err != nil {
		return nil, err
	}
	c.Strict = strict == 1
	return &c, nil
}

func (c *contractRule) end() time.Time {
	return c.StartDate.AddDate(0, 0, c.PeriodDays-1)
}

// handleUpdateContract 只允许改合约名；周期、起始日、初始额度都不可改。
func HandleUpdateContract(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	var req struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || len([]rune(title)) > 128 {
		platform.WriteError(w, http.StatusBadRequest, "合约名不能为空，且不超过 128 字")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" || platform.TodayDate().After(cur.end()) {
		platform.WriteError(w, http.StatusConflict, "合约周期已结束，不能修改规则")
		return
	}

	if cur.Title != title {
		if _, err := platform.DB.Exec("UPDATE contracts SET title = ? WHERE id = ?", title, id); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "修改合约失败")
			return
		}
		if cur.Strict {
			notify.NotifyRule(id, me, auth.CurrentAuth(r).Account, "rename", fmt.Sprintf(
				"把合约「%s」改名为「%s」", cur.Title, title,
			))
		}
	}

	writeContractView(w, me, id)
}

// handleAddGoal 新增目标从明天起生效，今天仍然按旧规则结算。
func HandleAddGoal(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req goalInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 64 {
		platform.WriteError(w, http.StatusBadRequest, "目标名不能为空，且不超过 64 字")
		return
	}
	if req.DailyQuota <= 0 {
		platform.WriteError(w, http.StatusBadRequest, "目标的每日额度必须大于 0")
		return
	}

	cur, goals, ok := loadEditableContract(w, r, me, id)
	if !ok {
		return
	}
	today := platform.TodayDate()
	if quota.DistinctGoalKeys(goals) >= maxGoals {
		platform.WriteError(w, http.StatusBadRequest, fmt.Sprintf("一个合约最多 %d 个目标", maxGoals))
		return
	}

	from := today.AddDate(0, 0, 1)
	if from.After(cur.end()) {
		platform.WriteError(w, http.StatusBadRequest, "合约明天就结束了，不能再加目标")
		return
	}

	next := make([]quota.GoalVersion, 0, len(goals)+1)
	next = append(next, goals...)
	next = append(next, quota.GoalVersion{Key: quota.NewGoalKey(), Name: name, Quota: req.DailyQuota, From: from})

	if msg, err := budgetCheck(me, id, cur.InitialQuota, cur.StartDate, cur.end(), goals, next); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取预算失败")
		return
	} else if msg != "" {
		platform.WriteError(w, http.StatusBadRequest, msg)
		return
	}

	if _, err := platform.DB.Exec(
		`INSERT INTO contract_goals
		        (contract_id, goal_key, name, daily_quota, effective_from, effective_to)
		 VALUES (?, ?, ?, ?, ?, NULL)`,
		id, next[len(next)-1].Key, name, req.DailyQuota, from.Format("2006-01-02"),
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "添加目标失败")
		return
	}

	if cur.Strict {
		notify.NotifyRule(id, me, auth.CurrentAuth(r).Account, "add_goal", fmt.Sprintf(
			"给合约「%s」加了目标「%s」，每天 ¥%s，明天起生效：合约总额度 ¥%s → ¥%s",
			cur.Title, name, notify.MoneyText(req.DailyQuota),
			notify.MoneyText(quota.TotalQuota(cur.InitialQuota, cur.StartDate, cur.end(), goals)),
			notify.MoneyText(quota.TotalQuota(cur.InitialQuota, cur.StartDate, cur.end(), next)),
		))
	}
	writeContractView(w, me, id)
}

// handleUpdateGoal 改名字即时生效；改每日额度从明天起生效，历史按快照不追溯。
// 同一天连续改两次会落在同一条「明天生效」的版本上，不会叠加出两条重叠版本。
func HandleUpdateGoal(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	key := r.PathValue("key")

	var req goalInput
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 64 {
		platform.WriteError(w, http.StatusBadRequest, "目标名不能为空，且不超过 64 字")
		return
	}
	if req.DailyQuota <= 0 {
		platform.WriteError(w, http.StatusBadRequest, "目标的每日额度必须大于 0")
		return
	}

	cur, goals, ok := loadEditableContract(w, r, me, id)
	if !ok {
		return
	}
	today := platform.TodayDate()

	var todayV, futureV *quota.GoalVersion
	var latest *quota.GoalVersion
	for i := range goals {
		if goals[i].Key != key {
			continue
		}
		latest = &goals[i]
		if goals[i].Covers(today) {
			todayV = &goals[i]
		} else if goals[i].From.After(today) {
			futureV = &goals[i]
		}
	}
	if latest == nil {
		platform.WriteError(w, http.StatusNotFound, "目标不存在")
		return
	}
	if todayV == nil && futureV == nil {
		platform.WriteError(w, http.StatusNotFound, "目标已结束")
		return
	}
	if todayV != nil && futureV == nil && !todayV.To.IsZero() && !todayV.To.After(today) {
		platform.WriteError(w, http.StatusNotFound, "目标已删除，明天起不再要求")
		return
	}
	base := todayV
	if base == nil {
		base = futureV
	}
	oldName, oldQuota := base.Name, base.Quota

	if oldQuota == req.DailyQuota {
		if oldName == name {
			writeContractView(w, me, id)
			return
		}
		if _, err := platform.DB.Exec(
			"UPDATE contract_goals SET name = ? WHERE contract_id = ? AND goal_key = ?",
			name, id, key,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "修改目标失败")
			return
		}
		if cur.Strict {
			notify.NotifyRule(id, me, auth.CurrentAuth(r).Account, "rename", fmt.Sprintf(
				"把合约「%s」的目标「%s」改名为「%s」", cur.Title, oldName, name,
			))
		}
		writeContractView(w, me, id)
		return
	}

	// 构造修改后的目标集合，用于月度额度校验与文案里的额度变化
	next := make([]quota.GoalVersion, 0, len(goals)+1)
	for _, g := range goals {
		switch {
		case g.Key != key:
			next = append(next, g)
		case futureV != nil && g.ID == futureV.ID:
			nv := g
			nv.Quota = req.DailyQuota
			nv.Name = name
			next = append(next, nv)
		case todayV != nil && g.ID == todayV.ID:
			closed := g
			closed.Name = name
			if futureV == nil {
				closed.To = today
			}
			next = append(next, closed)
		default:
			next = append(next, g)
		}
	}
	if futureV == nil {
		from := today.AddDate(0, 0, 1)
		if from.After(cur.end()) {
			platform.WriteError(w, http.StatusBadRequest, "合约明天就结束了，不能再改额度")
			return
		}
		next = append(next, quota.GoalVersion{Key: key, Name: name, Quota: req.DailyQuota, From: from})
	}

	if msg, err := budgetCheck(me, id, cur.InitialQuota, cur.StartDate, cur.end(), goals, next); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取预算失败")
		return
	} else if msg != "" {
		platform.WriteError(w, http.StatusBadRequest, msg)
		return
	}

	if _, err := platform.DB.Exec(
		"UPDATE contract_goals SET name = ? WHERE contract_id = ? AND goal_key = ?",
		name, id, key,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "修改目标失败")
		return
	}
	if futureV != nil {
		if _, err := platform.DB.Exec(
			"UPDATE contract_goals SET daily_quota = ? WHERE id = ?", req.DailyQuota, futureV.ID,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "修改目标失败")
			return
		}
	} else {
		if _, err := platform.DB.Exec(
			"UPDATE contract_goals SET effective_to = ? WHERE id = ?",
			today.Format("2006-01-02"), todayV.ID,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "修改目标失败")
			return
		}
		if _, err := platform.DB.Exec(
			`INSERT INTO contract_goals
			        (contract_id, goal_key, name, daily_quota, effective_from, effective_to)
			 VALUES (?, ?, ?, ?, ?, NULL)`,
			id, key, name, req.DailyQuota, today.AddDate(0, 0, 1).Format("2006-01-02"),
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "修改目标失败")
			return
		}
	}

	if cur.Strict {
		notify.NotifyRule(id, me, auth.CurrentAuth(r).Account, "quota", fmt.Sprintf(
			"把合约「%s」的「%s」从每天 ¥%s 改成 ¥%s，明天起生效：合约总额度 ¥%s → ¥%s",
			cur.Title, name,
			notify.MoneyText(oldQuota), notify.MoneyText(req.DailyQuota),
			notify.MoneyText(quota.TotalQuota(cur.InitialQuota, cur.StartDate, cur.end(), goals)),
			notify.MoneyText(quota.TotalQuota(cur.InitialQuota, cur.StartDate, cur.end(), next)),
		))
	}
	writeContractView(w, me, id)
}

// handleDeleteGoal 删除从明天起生效：今天仍要完成，避免「今天缺了就当场删掉」。
func HandleDeleteGoal(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	key := r.PathValue("key")

	cur, goals, ok := loadEditableContract(w, r, me, id)
	if !ok {
		return
	}
	today := platform.TodayDate()

	var latest *quota.GoalVersion
	var activeToday bool
	for i := range goals {
		if goals[i].Key != key {
			continue
		}
		latest = &goals[i]
		if goals[i].Covers(today) {
			activeToday = true
		}
	}
	if latest == nil {
		platform.WriteError(w, http.StatusNotFound, "目标不存在")
		return
	}
	if activeToday && len(quota.GoalKeysOn(goals, today)) <= 1 {
		platform.WriteError(w, http.StatusBadRequest, "至少要保留一个目标")
		return
	}

	checkins, err := quota.LoadCheckins(id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取打卡失败")
		return
	}
	before := quota.ComputeStats(cur.StartDate, cur.end(), cur.InitialQuota, goals, checkins, today)

	next := make([]quota.GoalVersion, 0, len(goals))
	for _, g := range goals {
		if g.Key != key {
			next = append(next, g)
			continue
		}
		switch {
		case g.From.After(today):
			// 还没生效的版本直接丢掉
		case g.Covers(today):
			closed := g
			closed.To = today
			next = append(next, closed)
		default:
			next = append(next, g)
		}
	}

	if _, err := platform.DB.Exec(
		"DELETE FROM contract_goals WHERE contract_id = ? AND goal_key = ? AND effective_from > ?",
		id, key, today.Format("2006-01-02"),
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "删除目标失败")
		return
	}
	if _, err := platform.DB.Exec(
		`UPDATE contract_goals SET effective_to = ?
		  WHERE contract_id = ? AND goal_key = ? AND effective_from <= ?
		    AND (effective_to IS NULL OR effective_to > ?)`,
		today.Format("2006-01-02"), id, key, today.Format("2006-01-02"), today.Format("2006-01-02"),
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "删除目标失败")
		return
	}

	if cur.Strict {
		past := before.GoalPast[key]
		done := before.GoalDone[key]
		detail := fmt.Sprintf("删除了合约「%s」的目标「%s」", cur.Title, latest.Name)
		if past > 0 {
			detail += fmt.Sprintf("：该目标 %d 天里完成 %d 天", past, done)
		}
		detail += fmt.Sprintf("，合约总额度 ¥%s → ¥%s",
			notify.MoneyText(quota.TotalQuota(cur.InitialQuota, cur.StartDate, cur.end(), goals)),
			notify.MoneyText(quota.TotalQuota(cur.InitialQuota, cur.StartDate, cur.end(), next)),
		)
		notify.NotifyRule(id, me, auth.CurrentAuth(r).Account, "delete_goal", detail)
	}
	writeContractView(w, me, id)
}

func loadEditableContract(w http.ResponseWriter, r *http.Request, userID, contractID int64) (*contractRule, []quota.GoalVersion, bool) {
	cur, err := loadContractRule(userID, contractID)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return nil, nil, false
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return nil, nil, false
	}
	if cur.Status != "active" || platform.TodayDate().After(cur.end()) {
		platform.WriteError(w, http.StatusConflict, "合约周期已结束，不能修改规则")
		return nil, nil, false
	}
	goals, err := quota.LoadGoals(contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取目标失败")
		return nil, nil, false
	}
	return cur, goals, true
}

func writeContractView(w http.ResponseWriter, userID, contractID int64) {
	view, err := loadContractView(userID, contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, view)
}

// handleSetStrict 开启严格模式；严格模式不能直接关闭，唯一出口是和平退出。
func HandleSetStrict(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能修改规则")
		return
	}
	if cur.Strict == req.Enabled {
		writeContractView(w, me, id)
		return
	}
	if !req.Enabled {
		platform.WriteError(w, http.StatusConflict, "严格模式不能直接关闭，请使用和平退出结束合约")
		return
	}
	if _, err := platform.DB.Exec("UPDATE contracts SET strict = 1 WHERE id = ?", id); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "修改严格模式失败")
		return
	}
	body := fmt.Sprintf("%s 开启了合约「%s」的严格模式", notify.ActorText(auth.CurrentAuth(r).Account), cur.Title)
	notify.InsertContractEvent(id, "strict_on", "", body)
	notify.NotifyContractSupervisors(id, me, "contract_rule_changed", notify.SeverityInfo, body, 0)

	writeContractView(w, me, id)
}

// handleAbandon 和平退出：今天仍是最后一天，明天起终止，不能恢复。
// 通知监督者但不推送承诺资料；历史记录与已解锁额度原样保留。
// 已认输合约只写提前退出标记（abandoned_on），保持 failed 与冻结快照，不通知监督者。
func HandleAbandon(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 200 {
		platform.WriteError(w, http.StatusBadRequest, "退出原因不超过 200 字")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status == "abandoned" || (cur.Status == "failed" && cur.AbandonedOn.Valid) {
		platform.WriteError(w, http.StatusConflict, "合约已退出")
		return
	}
	if cur.Status != "active" && cur.Status != "failed" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能和平退出")
		return
	}
	today := platform.TodayDate()
	if today.Before(cur.StartDate) {
		platform.WriteError(w, http.StatusConflict, "合约还没开始，暂不支持和平退出")
		return
	}
	if today.After(cur.end()) {
		if cur.Status == "failed" {
			platform.WriteError(w, http.StatusConflict, "合约周期已结束，无需退出")
		} else {
			platform.WriteError(w, http.StatusConflict, "合约周期已结束，请提交对账")
		}
		return
	}

	if cur.Status == "failed" {
		res, err := platform.DB.Exec(
			`UPDATE contracts SET abandoned_on = ?
			  WHERE id = ? AND user_id = ? AND status = 'failed' AND abandoned_on IS NULL`,
			today.Format("2006-01-02"), id, me,
		)
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "退出失败")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			platform.WriteError(w, http.StatusConflict, "合约状态已变化，请刷新后重试")
			return
		}
		detail := "认输后提前退出合约"
		if reason != "" {
			detail += "，原因：" + reason
		}
		notify.InsertContractEvent(id, "exited", "exited", detail)
		if err := mutual.EndMutualPairsForContract(id, today, mutual.MutualReasonFailed); err != nil {
			log.Printf("结束互相监督关系失败: %v", err)
		}
		writeContractView(w, me, id)
		return
	}

	res, err := platform.DB.Exec(
		`UPDATE contracts SET status = 'abandoned', abandoned_on = ?
		  WHERE id = ? AND user_id = ? AND status = 'active'`,
		today.Format("2006-01-02"), id, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "和平退出失败")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		platform.WriteError(w, http.StatusConflict, "合约状态已变化，请刷新后重试")
		return
	}

	if reason == "" {
		reason = "因为各种原因，我不玩了"
	}
	notify.InsertContractEvent(id, "abandoned", "abandoned", "和平退出合约，原因："+reason)
	body := fmt.Sprintf("%s 和平退出了合约「%s」，原因：%s。合约将于今天结束后终止，历史记录保留；承诺资料不会推送。",
		notify.ActorText(auth.CurrentAuth(r).Account), cur.Title, reason)
	notify.NotifyContractSupervisors(id, me, "contract_abandoned", notify.SeverityCritical, body, 0)
	if err := mutual.EndMutualPairsForContract(id, today, mutual.MutualReasonAbandoned); err != nil {
		log.Printf("结束互相监督关系失败: %v", err)
	}

	writeContractView(w, me, id)
}

// handleUseExtension 只延后提交截止日，不改变合约周期与日历。
func HandleUseExtension(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能延期")
		return
	}
	if cur.ExtendedUntil.Valid {
		platform.WriteError(w, http.StatusConflict, "已经使用过延期")
		return
	}

	endDate := cur.end()
	today := platform.TodayDate()
	if !today.After(endDate) {
		platform.WriteError(w, http.StatusBadRequest, "合约还没到提交截止日")
		return
	}
	if int(today.Sub(endDate).Hours()/24) >= 7 {
		platform.WriteError(w, http.StatusBadRequest, "已超过 7 天，不能使用延期")
		return
	}

	deadline := today.AddDate(0, 0, 7)
	if _, err := platform.DB.Exec(
		"UPDATE contracts SET extended_due_date = ? WHERE id = ?", deadline.Format("2006-01-02"), id,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "延期失败")
		return
	}

	notify.InsertContractEvent(id, "extension_used", "", "提交截止日延期至 "+deadline.Format("2006-01-02"))
	notify.NotifyContractSupervisors(id, me, "contract_extended", notify.SeverityInfo, fmt.Sprintf(
		"%s 把合约「%s」的提交截止日延期到 %s",
		notify.ActorText(auth.CurrentAuth(r).Account), cur.Title, deadline.Format("2006-01-02"),
	), 0)

	writeContractView(w, me, id)
}
