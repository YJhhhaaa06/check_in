package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"checkin/internal/auth"
	"checkin/internal/notify"
	"checkin/internal/platform"
	"checkin/internal/quota"
)

// 用户级上限只约束「制定目标时」，不在解锁时做闸门：
// 只要创建与修改目标时每个自然月的发出额度都不超过 M，运行时就永远不会超。

type budgetView struct {
	MonthlyBudget int64  `json:"monthlyBudget"` // M，单位分
	DailyLimit    int64  `json:"dailyLimit"`    // M ÷ 30，单位分
	UsedThisMonth int64  `json:"usedThisMonth"` // 本月已发出的额度
	Remaining     int64  `json:"remaining"`
	Month         string `json:"month"`
	DaysInMonth   int    `json:"daysInMonth"`
}

func loadMonthlyBudget(userID int64) (int64, error) {
	var total int64
	err := platform.DB.QueryRow("SELECT monthly_budget FROM users WHERE id = ?", userID).Scan(&total)
	return total, err
}

func loadBudget(userID int64) (*budgetView, error) {
	total, err := loadMonthlyBudget(userID)
	if err != nil {
		return nil, err
	}
	today := platform.TodayDate()
	from := quota.MonthStart(today)
	to := quota.MonthEndOf(today)

	used, err := otherUsageInMonth(userID, 0, from, to)
	if err != nil {
		return nil, err
	}
	remaining := total - used
	if remaining < 0 {
		remaining = 0
	}
	return &budgetView{
		MonthlyBudget: total,
		DailyLimit:    total / 30,
		UsedThisMonth: used,
		Remaining:     remaining,
		Month:         quota.MonthLabel(today),
		DaysInMonth:   to.Day(),
	}, nil
}

// otherUsageInMonth 汇总用户其他合约在 [from, to] 内发出的额度。
func otherUsageInMonth(userID, excludeID int64, from, to time.Time) (int64, error) {
	rows, err := platform.DB.Query(
		`SELECT id, start_date, period_days, initial_quota, status, abandoned_on, failed_on
		   FROM contracts
		  WHERE user_id = ? AND id <> ? AND status <> 'archived'
		    AND start_date <= ?
		    AND (CASE WHEN status = 'abandoned' AND abandoned_on IS NOT NULL
		              THEN abandoned_on
		              WHEN status = 'failed' AND failed_on IS NOT NULL
		              THEN failed_on
		              ELSE DATE_ADD(start_date, INTERVAL period_days - 1 DAY) END) >= ?`,
		userID, excludeID, to.Format("2006-01-02"), from.Format("2006-01-02"),
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	type item struct {
		id        int64
		start     time.Time
		days      int
		initial   int64
		status    string
		abandoned sql.NullTime
		failed    sql.NullTime
	}
	list := make([]item, 0, 4)
	for rows.Next() {
		var it item
		if err := rows.Scan(
			&it.id, &it.start, &it.days, &it.initial, &it.status, &it.abandoned, &it.failed,
		); err != nil {
			return 0, err
		}
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	total := int64(0)
	for _, it := range list {
		goals, err := quota.LoadGoals(it.id)
		if err != nil {
			return 0, err
		}
		end := it.start.AddDate(0, 0, it.days-1)
		if it.status == "abandoned" && it.abandoned.Valid && it.abandoned.Time.Before(end) {
			end = it.abandoned.Time
		}
		// 认输后不再解锁额度，月度占用只算到认输日；周期重叠仍按原周期占满。
		if it.status == "failed" && it.failed.Valid && it.failed.Time.Before(end) {
			end = it.failed.Time
		}
		total += quota.ContractUsageInMonth(it.initial, it.start, end, goals, from, to)
	}
	return total, nil
}

// budgetCheck 校验合约在每个自然月的发出额度不超过 M。
// oldGoals 为旧目标集合（新建时传 nil），newGoals 为修改后的集合；参数都是完整集合。
func budgetCheck(userID, contractID int64, initial int64, start, end time.Time, oldGoals, newGoals []quota.GoalVersion) (string, error) {
	monthly, err := loadMonthlyBudget(userID)
	if err != nil {
		return "", err
	}
	if monthly <= 0 {
		return "请先设置每月可花额度", nil
	}

	for m := quota.MonthStart(start); !m.After(end); m = m.AddDate(0, 1, 0) {
		mEnd := quota.MonthEndOf(m)
		others, err := otherUsageInMonth(userID, contractID, m, mEnd)
		if err != nil {
			return "", err
		}
		need := quota.ContractUsageInMonth(initial, start, end, newGoals, m, mEnd)
		was := quota.ContractUsageInMonth(initial, start, end, oldGoals, m, mEnd)
		if others+need <= monthly {
			continue
		}

		rest := monthly - others - was
		if rest < 0 {
			rest = 0
		}
		delta := need - was
		if delta < 0 {
			delta = 0
		}
		return fmt.Sprintf(
			"%s的额度只剩 ¥%s，这次要多占 ¥%s；把每月可花提到 ¥%s，或把每日额度降下来",
			quota.MonthLabel(m), notify.MoneyText(rest), notify.MoneyText(delta), notify.MoneyText(others+need),
		), nil
	}
	return "", nil
}

// peakMonthlyUsage 返回已承诺合约里占用最高的自然月，用于限制调低月预算。
func peakMonthlyUsage(userID int64) (int64, string, error) {
	var minStart, maxEnd sql.NullTime
	if err := platform.DB.QueryRow(
		`SELECT MIN(start_date),
		        MAX(CASE WHEN status = 'abandoned' AND abandoned_on IS NOT NULL
		                 THEN abandoned_on
		                 WHEN status = 'failed' AND failed_on IS NOT NULL
		                 THEN failed_on
		                 ELSE DATE_ADD(start_date, INTERVAL period_days - 1 DAY) END)
		   FROM contracts WHERE user_id = ? AND status <> 'archived'`, userID,
	).Scan(&minStart, &maxEnd); err != nil {
		return 0, "", err
	}
	if !minStart.Valid || !maxEnd.Valid {
		return 0, "", nil
	}

	peak := int64(0)
	peakMonth := quota.MonthLabel(minStart.Time)
	for m := quota.MonthStart(minStart.Time); !m.After(maxEnd.Time); m = m.AddDate(0, 1, 0) {
		usage, err := otherUsageInMonth(userID, 0, m, quota.MonthEndOf(m))
		if err != nil {
			return 0, "", err
		}
		if usage > peak {
			peak = usage
			peakMonth = quota.MonthLabel(m)
		}
	}
	return peak, peakMonth, nil
}

func HandleGetBudget(w http.ResponseWriter, r *http.Request) {
	b, err := loadBudget(auth.CurrentUser(r))
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取预算失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, b)
}

func HandleSetBudget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MonthlyBudget int64 `json:"monthlyBudget"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.MonthlyBudget <= 0 {
		platform.WriteError(w, http.StatusBadRequest, "每月可花额度必须大于 0")
		return
	}

	me := auth.CurrentUser(r)
	peak, when, err := peakMonthlyUsage(me)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取预算失败")
		return
	}
	if req.MonthlyBudget < peak {
		platform.WriteError(w, http.StatusBadRequest, fmt.Sprintf(
			"%s已经承诺了 ¥%s，每月可花不能低于它", when, notify.MoneyText(peak),
		))
		return
	}
	if _, err := platform.DB.Exec(
		"UPDATE users SET monthly_budget = ? WHERE id = ?", req.MonthlyBudget, me,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "保存预算失败")
		return
	}
	b, err := loadBudget(me)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取预算失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, b)
}

// backfillBudgets 给从未设置过每月可花的旧用户，按现有合约的月度占用回填。
func BackfillBudgets() error {
	rows, err := platform.DB.Query("SELECT id FROM users WHERE monthly_budget = 0")
	if err != nil {
		return err
	}
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, id := range ids {
		peak, _, err := peakMonthlyUsage(id)
		if err != nil {
			return err
		}
		if peak <= 0 {
			continue
		}
		if _, err := platform.DB.Exec("UPDATE users SET monthly_budget = ? WHERE id = ?", peak, id); err != nil {
			return err
		}
	}
	return nil
}
