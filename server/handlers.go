package main

import (
	"context"
	"crypto/rand"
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

// ---------- 通用 ----------

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func todayDate() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

// ---------- 身份 ----------

type ctxKey struct{}

var userKey ctxKey

func withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := ensureUser(w, r)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "身份初始化失败")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, id)))
	})
}

func currentUser(r *http.Request) int64 {
	return r.Context().Value(userKey).(int64)
}

func ensureUser(w http.ResponseWriter, r *http.Request) (int64, error) {
	if c, err := r.Cookie("ck_uid"); err == nil && c.Value != "" {
		var id int64
		err := db.QueryRow("SELECT id FROM users WHERE owner_key = ?", c.Value).Scan(&id)
		if err == nil {
			return id, nil
		}
		if err != sql.ErrNoRows {
			return 0, err
		}
	}

	key := newUUID()
	res, err := db.Exec("INSERT INTO users (owner_key) VALUES (?)", key)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "ck_uid",
		Value:    key,
		Path:     "/",
		HttpOnly: true,
		MaxAge:   3600 * 24 * 365,
		SameSite: http.SameSiteLaxMode,
	})
	return id, nil
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ---------- 合约视图 ----------

type contractRow struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	MonthlyBudget int64  `json:"monthlyBudget"` // 分
	PeriodDays    int    `json:"periodDays"`
	StartDate     string `json:"startDate"`
	InitialQuota  int64  `json:"initialQuota"` // 分
	DailyUnlock   int64  `json:"dailyUnlock"`  // 分
	Status        string `json:"status"`
}

type dayCell struct {
	Date     string `json:"date"`
	Checked  bool   `json:"checked"`
	Missed   bool   `json:"missed"`
	IsToday  bool   `json:"isToday"`
	IsFuture bool   `json:"isFuture"`
}

type contractView struct {
	contractRow
	CheckinDays int       `json:"checkinDays"`
	Elapsed     int       `json:"elapsed"`
	Unlocked    int64     `json:"unlocked"` // 分
	Cap         int64     `json:"cap"`      // 分
	Lost        int64     `json:"lost"`     // 分
	Calendar    []dayCell `json:"calendar"`
}

func loadContractView(userID, contractID int64) (*contractView, error) {
	var c contractRow
	var start time.Time
	err := db.QueryRow(
		`SELECT id, title, monthly_budget, period_days, start_date, initial_quota, daily_unlock, status
		   FROM contracts WHERE id = ? AND user_id = ?`, contractID, userID,
	).Scan(&c.ID, &c.Title, &c.MonthlyBudget, &c.PeriodDays, &start,
		&c.InitialQuota, &c.DailyUnlock, &c.Status)
	if err != nil {
		return nil, err
	}
	c.StartDate = start.Format("2006-01-02")

	checked := map[string]bool{}
	rows, err := db.Query("SELECT checkin_date FROM checkins WHERE contract_id = ?", contractID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		checked[d.Format("2006-01-02")] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	q := newQuota(c.MonthlyBudget, c.PeriodDays)
	today := todayDate()

	cal := make([]dayCell, 0, c.PeriodDays)
	checkinDays, elapsed, missed := 0, 0, 0
	for i := 0; i < c.PeriodDays; i++ {
		d := start.AddDate(0, 0, i)
		ds := d.Format("2006-01-02")
		ok := checked[ds]
		future := d.After(today)
		isToday := d.Equal(today)

		cal = append(cal, dayCell{
			Date:     ds,
			Checked:  ok,
			Missed:   !ok && !future && !isToday,
			IsToday:  isToday,
			IsFuture: future,
		})
		if ok {
			checkinDays++
		}
		if !future {
			elapsed++
		}
		if !ok && !future && !isToday {
			missed++
		}
	}

	return &contractView{
		contractRow: c,
		CheckinDays: checkinDays,
		Elapsed:     elapsed,
		Unlocked:    q.Unlocked(checkinDays),
		Cap:         c.MonthlyBudget,
		Lost:        q.Lost(missed),
		Calendar:    cal,
	}, nil
}

// ---------- 合约接口 ----------

func handleCreateContract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title         string `json:"title"`
		MonthlyBudget int64  `json:"monthlyBudget"` // 分
		PeriodDays    int    `json:"periodDays"`
		StartDate     string `json:"startDate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len([]rune(req.Title)) > 128 {
		writeError(w, http.StatusBadRequest, "目标名不能为空，且不超过 128 字")
		return
	}
	if req.MonthlyBudget <= 0 {
		writeError(w, http.StatusBadRequest, "月度预算必须大于 0")
		return
	}
	if req.PeriodDays < 1 || req.PeriodDays > 366 {
		writeError(w, http.StatusBadRequest, "周期天数需在 1–366 之间")
		return
	}
	start, err := time.ParseInLocation("2006-01-02", req.StartDate, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "起始日期格式应为 YYYY-MM-DD")
		return
	}

	q := newQuota(req.MonthlyBudget, req.PeriodDays)
	res, err := db.Exec(
		`INSERT INTO contracts (user_id, title, monthly_budget, period_days, start_date, initial_quota, daily_unlock)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		currentUser(r), req.Title, req.MonthlyBudget, req.PeriodDays,
		start.Format("2006-01-02"), q.Initial, q.Daily,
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

	view, err := loadContractView(currentUser(r), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func handleListContracts(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT id FROM contracts WHERE user_id = ? ORDER BY id DESC", currentUser(r))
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

// handleCheckin 只接受「今天」，这是「不能补卡」的落地点。
func handleCheckin(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	var start time.Time
	var days int
	var status string
	err = db.QueryRow(
		"SELECT start_date, period_days, status FROM contracts WHERE id = ? AND user_id = ?",
		id, currentUser(r),
	).Scan(&start, &days, &status)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if status != "active" {
		writeError(w, http.StatusConflict, "合约已结束，无法打卡")
		return
	}

	today := todayDate()
	end := start.AddDate(0, 0, days-1)
	if today.Before(start) || today.After(end) {
		writeError(w, http.StatusBadRequest, "今天不在合约周期内，无法打卡")
		return
	}

	if _, err = db.Exec(
		"INSERT INTO checkins (contract_id, checkin_date) VALUES (?, ?)",
		id, today.Format("2006-01-02"),
	); err != nil {
		if strings.Contains(err.Error(), "Duplicate entry") {
			writeError(w, http.StatusConflict, "今天已经打过卡了")
			return
		}
		writeError(w, http.StatusInternalServerError, "打卡失败")
		return
	}

	view, err := loadContractView(currentUser(r), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// ---------- 对账 ----------

type settlementResult struct {
	TotalSpent     int64 `json:"totalSpent"` // 分
	Unlocked       int64 `json:"unlocked"`   // 分
	Over           int64 `json:"over"`       // 分
	CompletionRate int   `json:"completionRate"`
	CheckinDays    int   `json:"checkinDays"`
	Elapsed        int   `json:"elapsed"`
	Verdict        string `json:"verdict"`
	Threshold      int   `json:"threshold"`
}

// handleSettlement 接收客户端聚合后的日总额，做月末对账。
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

	completion := 0
	if view.Elapsed > 0 {
		completion = int(float64(view.CheckinDays) / float64(view.Elapsed) * 100)
	}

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

	writeJSON(w, http.StatusOK, settlementResult{
		TotalSpent:     total,
		Unlocked:       view.Unlocked,
		Over:           over,
		CompletionRate: completion,
		CheckinDays:    view.CheckinDays,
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
		CheckinDays: view.CheckinDays,
		Elapsed:     view.Elapsed,
		Threshold:   completionThreshold,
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

// ---------- 监督者 ----------

// handleCreateSupervisor 生成或复用一条只读分享链接。
func handleCreateSupervisor(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	if _, err := loadContractView(currentUser(r), id); err != nil {
		if err == sql.ErrNoRows {
			writeError(w, http.StatusNotFound, "合约不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	var token string
	err = db.QueryRow("SELECT token FROM supervisors WHERE contract_id = ? LIMIT 1", id).Scan(&token)
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]string{"token": token})
		return
	}
	if err != sql.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "读取监督链接失败")
		return
	}

	token = newUUID()
	if _, err := db.Exec("INSERT INTO supervisors (contract_id, token) VALUES (?, ?)", id, token); err != nil {
		writeError(w, http.StatusInternalServerError, "创建监督链接失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"token": token})
}

type sharedView struct {
	Title       string    `json:"title"`
	StartDate   string    `json:"startDate"`
	PeriodDays  int       `json:"periodDays"`
	CheckinDays int       `json:"checkinDays"`
	Elapsed     int       `json:"elapsed"`
	Completion  int       `json:"completionRate"`
	Unlocked    int64     `json:"unlocked"` // 分
	Cap         int64     `json:"cap"`      // 分
	Status      string    `json:"status"`
	Verdict     string    `json:"verdict"`
	TotalSpent  int64     `json:"totalSpent"` // 分
	Over        int64     `json:"over"`       // 分
	Threshold   int       `json:"threshold"`
	Calendar    []dayCell `json:"calendar"`
}

// handleSharedView 供监督者访问，不需要身份，只读。
func handleSharedView(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")

	var contractID int64
	err := db.QueryRow("SELECT contract_id FROM supervisors WHERE token = ?", token).Scan(&contractID)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "链接无效")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取链接失败")
		return
	}

	var userID int64
	if err := db.QueryRow("SELECT user_id FROM contracts WHERE id = ?", contractID).Scan(&userID); err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	view, err := loadContractView(userID, contractID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	out := sharedView{
		Title:       view.Title,
		StartDate:   view.StartDate,
		PeriodDays:  view.PeriodDays,
		CheckinDays: view.CheckinDays,
		Elapsed:     view.Elapsed,
		Unlocked:    view.Unlocked,
		Cap:         view.Cap,
		Status:      view.Status,
		Threshold:   completionThreshold,
		Calendar:    view.Calendar,
	}
	if view.Elapsed > 0 {
		out.Completion = int(float64(view.CheckinDays) / float64(view.Elapsed) * 100)
	}

	var totalSpent, unlockedAtSettle, over int64
	err = db.QueryRow(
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
		writeError(w, http.StatusInternalServerError, "读取结算失败")
		return
	}

	writeJSON(w, http.StatusOK, out)
}
