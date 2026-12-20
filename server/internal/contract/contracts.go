package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"checkin/internal/auth"
	"checkin/internal/platform"
	"checkin/internal/quota"
)

// maxPeriodDays 是单个合约的周期上限：再长就看不到对账反馈了。
const maxPeriodDays = 90

const maxGoals = 12

// ---------- 目标输入 ----------

type goalInput struct {
	Name       string `json:"name"`
	DailyQuota int64  `json:"dailyQuota"` // 分
}

func buildGoals(in []goalInput, from time.Time) (string, []quota.GoalVersion) {
	if len(in) == 0 {
		return "至少要有一个目标", nil
	}
	if len(in) > maxGoals {
		return fmt.Sprintf("一个合约最多 %d 个目标", maxGoals), nil
	}
	out := make([]quota.GoalVersion, 0, len(in))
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
		out = append(out, quota.GoalVersion{Key: quota.NewGoalKey(), Name: name, Quota: g.DailyQuota, From: from})
	}
	return "", out
}

func insertGoalVersions(contractID int64, goals []quota.GoalVersion) error {
	for _, g := range goals {
		if _, err := platform.DB.Exec(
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
// 和平退出或认输后提前退出的合约只占用到 abandoned_on，不按原周期占位。
func overlapContract(userID int64, start, end time.Time) (string, error) {
	var title string
	var s, effectiveEnd time.Time
	err := platform.DB.QueryRow(
		`SELECT title, start_date,
		        CASE WHEN abandoned_on IS NOT NULL
		             THEN abandoned_on
		             ELSE DATE_ADD(start_date, INTERVAL period_days - 1 DAY) END
		   FROM contracts
		  WHERE user_id = ? AND status <> 'archived'
		    AND start_date <= ?
		    AND (CASE WHEN abandoned_on IS NOT NULL
		              THEN abandoned_on
		              ELSE DATE_ADD(start_date, INTERVAL period_days - 1 DAY) END) >= ?
		  LIMIT 1`,
		userID, end.Format("2006-01-02"), start.Format("2006-01-02"),
	).Scan(&title, &s, &effectiveEnd)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("同一时间只能有一个合约，「%s」占着 %s 至 %s",
		title, s.Format("2006-01-02"), effectiveEnd.Format("2006-01-02")), nil
}

// ---------- 合约接口 ----------

func HandleCreateContract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title        string      `json:"title"`
		InitialQuota int64       `json:"initialQuota"` // 分
		PeriodDays   int         `json:"periodDays"`
		StartDate    string      `json:"startDate"`
		Strict       bool        `json:"strict"`
		Goals        []goalInput `json:"goals"`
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
	if req.InitialQuota < 0 {
		platform.WriteError(w, http.StatusBadRequest, "初始额度不能为负数")
		return
	}
	if req.PeriodDays < 1 || req.PeriodDays > maxPeriodDays {
		platform.WriteError(w, http.StatusBadRequest, fmt.Sprintf("周期天数需在 1–%d 之间", maxPeriodDays))
		return
	}
	start, err := time.ParseInLocation("2006-01-02", req.StartDate, time.Local)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "起始日期格式应为 YYYY-MM-DD")
		return
	}
	if start.Before(platform.TodayDate()) {
		platform.WriteError(w, http.StatusBadRequest, "起始日不能早于今天")
		return
	}
	msg, goals := buildGoals(req.Goals, start)
	if msg != "" {
		platform.WriteError(w, http.StatusBadRequest, msg)
		return
	}

	end := start.AddDate(0, 0, req.PeriodDays-1)
	me := auth.CurrentUser(r)

	if msg, err := overlapContract(me, start, end); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	} else if msg != "" {
		platform.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	if msg, err := budgetCheck(me, 0, req.InitialQuota, start, end, nil, goals); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取预算失败")
		return
	} else if msg != "" {
		platform.WriteError(w, http.StatusBadRequest, msg)
		return
	}

	res, err := platform.DB.Exec(
		`INSERT INTO contracts (user_id, title, period_days, start_date, initial_quota, strict)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		me, title, req.PeriodDays, start.Format("2006-01-02"), req.InitialQuota, req.Strict,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "创建合约失败")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "创建合约失败")
		return
	}
	if err := insertGoalVersions(id, goals); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "创建目标失败")
		return
	}

	view, err := loadContractView(me, id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	platform.WriteJSON(w, http.StatusCreated, view)
}

func HandleListContracts(w http.ResponseWriter, r *http.Request) {
	rows, err := platform.DB.Query(
		"SELECT id FROM contracts WHERE user_id = ? AND status <> 'archived' "+
			"ORDER BY start_date DESC, id DESC",
		auth.CurrentUser(r),
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
			return
		}
		ids = append(ids, id)
	}
	rows.Close()

	views := make([]*contractView, 0, len(ids))
	for _, id := range ids {
		v, err := loadContractView(auth.CurrentUser(r), id)
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
			return
		}
		views = append(views, v)
	}
	platform.WriteJSON(w, http.StatusOK, views)
}

func HandleGetContract(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	v, err := loadContractView(auth.CurrentUser(r), id)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, v)
}
