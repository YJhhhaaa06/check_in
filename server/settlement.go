package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// completionThreshold 完成率低于该值（百分比）即视为违约。
const completionThreshold = 60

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
	if view.Status == "abandoned" && view.AbandonedOn != "" {
		if t, perr := time.ParseInLocation("2006-01-02", view.AbandonedOn, time.Local); perr == nil && t.Before(end) {
			end = t
		}
		// 退出当天仍是最后一天，等这一天完整结束再允许最终对账。
		if !todayDate().After(end) {
			writeError(w, http.StatusBadRequest, "今天仍是合约最后一天，明天可提交最终对账")
			return
		}
	}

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

	if view.Status != "abandoned" {
		if _, err := db.Exec("UPDATE contracts SET status = 'settled' WHERE id = ?", id); err != nil {
			writeError(w, http.StatusInternalServerError, "更新合约状态失败")
			return
		}
	}

	if prevErr == sql.ErrNoRows || prevTotal != total || prevVerdict != verdict {
		// 和平退出的合约不再推送承诺资料。
		pledgeVersion := latestPledgeImageVersion(id)
		if view.Status == "abandoned" {
			pledgeVersion = 0
		}
		notifySupervisors(id, currentUser(r), currentAuth(r).Account, view.Title, total, verdict, pledgeVersion)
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
