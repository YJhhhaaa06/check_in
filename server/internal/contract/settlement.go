package contract

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"checkin/internal/auth"
	"checkin/internal/mutual"
	"checkin/internal/notify"
	"checkin/internal/platform"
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
	Provisional    bool   `json:"provisional"`  // true=进行中的预对账，不写库、不推送
	FinalCeiling   int64  `json:"finalCeiling"` // 最终可解锁上限，分
	Lost           int64  `json:"lost"`         // 已断签损失，分
	Recoverable    bool   `json:"recoverable"`  // 按当前支出，之后全勤是否还能追回
}

// shouldPreviewSettlement 判断进行中的提交是否只是预对账：
// 周期内（含结束日当天）是预对账；结束日次日起才是正式对账。
func shouldPreviewSettlement(status string, today, end time.Time) bool {
	return status == "active" && !today.After(end)
}

// handleSettlement 接收客户端聚合后的日总额，做合约级对账。
// 明细不出浏览器：这里只拿到「每天花了多少」。
func HandleSettlement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	var req struct {
		DailyTotals []struct {
			Date   string `json:"date"`
			Amount int64  `json:"amount"` // 分
		} `json:"dailyTotals"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	view, err := loadContractView(auth.CurrentUser(r), id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	switch view.Status {
	case "settled":
		platform.WriteError(w, http.StatusConflict, "合约已结算，不能重复对账")
		return
	case "failed":
		platform.WriteError(w, http.StatusConflict, "合约已认输，不需要对账")
		return
	case "active", "abandoned":
		// 只有进行中与和平退出可以走对账（预对账或最终对账）。
	default:
		platform.WriteError(w, http.StatusConflict, "合约已归档，不能对账")
		return
	}

	start, err := time.ParseInLocation("2006-01-02", view.StartDate, time.Local)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "合约起始日异常")
		return
	}
	end := start.AddDate(0, 0, view.PeriodDays-1)
	today := platform.TodayDate()
	if view.Status == "abandoned" && view.AbandonedOn != "" {
		if t, perr := time.ParseInLocation("2006-01-02", view.AbandonedOn, time.Local); perr == nil && t.Before(end) {
			end = t
		}
		// 退出当天仍是最后一天，等这一天完整结束再允许最终对账。
		if !today.After(end) {
			platform.WriteError(w, http.StatusBadRequest, "今天仍是合约最后一天，明天可提交最终对账")
			return
		}
	}
	if today.Before(start) {
		platform.WriteError(w, http.StatusBadRequest, "合约还没开始，不能对账")
		return
	}

	// 周期内（含结束日当天）提前提交账单只做预对账：不写结算、不改状态、不推送监督者。
	// 结束日的次日才进入正式对账；和平退出同样等退出日完整结束后再正式对账。
	provisional := shouldPreviewSettlement(view.Status, today, end)
	cutoff := end
	if provisional {
		cutoff = today
	}

	// 只统计截止日之前的支出：预对账算到今天，正式对账算到周期结束。
	var total int64
	for _, d := range req.DailyTotals {
		day, perr := time.ParseInLocation("2006-01-02", d.Date, time.Local)
		if perr != nil || d.Amount <= 0 {
			continue
		}
		if day.Before(start) || day.After(cutoff) {
			continue
		}
		total += d.Amount
	}

	over := total - view.Unlocked
	if over < 0 {
		over = 0
	}

	if provisional {
		platform.WriteJSON(w, http.StatusOK, settlementResult{
			TotalSpent:     total,
			Unlocked:       view.Unlocked,
			Over:           over,
			Earned:         view.Earned,
			Possible:       view.Possible,
			CompletionRate: view.CompletionRate,
			FullDays:       view.FullDays,
			Elapsed:        view.Elapsed,
			Verdict:        "",
			Threshold:      completionThreshold,
			Provisional:    true,
			FinalCeiling:   view.FinalCeiling,
			Lost:           view.Lost,
			Recoverable:    total <= view.FinalCeiling,
		})
		return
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

	var prevTotal int64
	var prevVerdict string
	prevErr := platform.DB.QueryRow(
		"SELECT total_spent, verdict FROM settlements WHERE contract_id = ?", id,
	).Scan(&prevTotal, &prevVerdict)
	if prevErr != nil && prevErr != sql.ErrNoRows {
		platform.WriteError(w, http.StatusInternalServerError, "读取结算失败")
		return
	}

	if _, err := platform.DB.Exec(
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
		platform.WriteError(w, http.StatusInternalServerError, "写入结算失败")
		return
	}

	if view.Status != "abandoned" {
		if _, err := platform.DB.Exec("UPDATE contracts SET status = 'settled' WHERE id = ?", id); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "更新合约状态失败")
			return
		}
	}
	// 正式对账按当前已确认结算；仍待确认的打卡统一关闭，之后不能再确认，也不改快照。
	if err := mutual.ExpirePendingCheckinsForContract(id); err != nil {
		log.Printf("关闭待确认打卡失败: %v", err)
	}

	if prevErr == sql.ErrNoRows || prevTotal != total || prevVerdict != verdict {
		// 和平退出的合约不再推送承诺资料。
		pledgeVersion := latestPledgeImageVersion(id)
		if view.Status == "abandoned" {
			pledgeVersion = 0
		}
		notify.NotifySupervisors(id, auth.CurrentUser(r), auth.CurrentAuth(r).Account, view.Title, total, verdict, pledgeVersion)
	}
	// 先通知监督者（含互相监督伙伴），再结束关系，避免伙伴漏收对账结果。
	endReason := mutual.MutualReasonSettled
	if view.Status == "abandoned" {
		endReason = mutual.MutualReasonAbandoned
	}
	if err := mutual.EndMutualPairsForContract(id, end, endReason); err != nil {
		log.Printf("结束互相监督关系失败: %v", err)
	}

	platform.WriteJSON(w, http.StatusOK, settlementResult{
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
		Provisional:    false,
		FinalCeiling:   view.FinalCeiling,
		Lost:           view.Lost,
		Recoverable:    !overspent,
	})
}

// handleGetSettlement 读取最近一次对账结果。
func HandleGetSettlement(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	view, err := loadContractView(auth.CurrentUser(r), id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	s := settlementResult{
		Elapsed:   view.Elapsed,
		FullDays:  view.FullDays,
		Earned:    view.Earned,
		Possible:  view.Possible,
		Threshold: completionThreshold,
	}
	err = platform.DB.QueryRow(
		`SELECT total_spent, unlocked_quota, completion_rate, verdict
		   FROM settlements WHERE contract_id = ?`, id,
	).Scan(&s.TotalSpent, &s.Unlocked, &s.CompletionRate, &s.Verdict)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "尚未对账")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取结算失败")
		return
	}

	s.Over = s.TotalSpent - s.Unlocked
	if s.Over < 0 {
		s.Over = 0
	}
	s.FinalCeiling = s.Unlocked
	s.Lost = view.Lost
	s.Recoverable = s.Over == 0
	platform.WriteJSON(w, http.StatusOK, s)
}
