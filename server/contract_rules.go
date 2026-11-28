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

type contractRule struct {
	ID            int64
	UserID        int64
	Title         string
	MonthlyBudget int64
	PeriodDays    int
	StartDate     time.Time
	Status        string
	Strict        bool
	ExtendedUntil sql.NullTime
}

func loadContractRule(userID, contractID int64) (*contractRule, error) {
	var c contractRule
	var strict int
	err := db.QueryRow(
		`SELECT id, user_id, title, monthly_budget, period_days, start_date, status, strict, extended_due_date
		   FROM contracts WHERE id = ? AND user_id = ?`, contractID, userID,
	).Scan(
		&c.ID, &c.UserID, &c.Title, &c.MonthlyBudget, &c.PeriodDays,
		&c.StartDate, &c.Status, &strict, &c.ExtendedUntil,
	)
	if err != nil {
		return nil, err
	}
	c.Strict = strict == 1
	return &c, nil
}

// handleUpdateContract 只允许改目标名与预算；周期和起始日改了会让历史日历失去意义。
func handleUpdateContract(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	var req struct {
		Title         string `json:"title"`
		MonthlyBudget int64  `json:"monthlyBudget"`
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

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		writeError(w, http.StatusConflict, "合约已结束，不能修改规则")
		return
	}
	if msg, err := allocationError(me, cur.MonthlyBudget, req.MonthlyBudget); err != nil {
		writeError(w, http.StatusInternalServerError, "读取预算失败")
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	var changes []string
	if cur.Title != req.Title {
		changes = append(changes, fmt.Sprintf("目标「%s」→「%s」", cur.Title, req.Title))
	}
	if cur.MonthlyBudget != req.MonthlyBudget {
		changes = append(changes, fmt.Sprintf(
			"预算 ¥%s → ¥%s", moneyText(cur.MonthlyBudget), moneyText(req.MonthlyBudget),
		))
	}
	if len(changes) == 0 {
		view, err := loadContractView(me, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "读取合约失败")
			return
		}
		writeJSON(w, http.StatusOK, view)
		return
	}

	q := newQuota(req.MonthlyBudget, cur.PeriodDays)
	if _, err := db.Exec(
		`UPDATE contracts SET title = ?, monthly_budget = ?, initial_quota = ?, daily_unlock = ?
		  WHERE id = ?`,
		req.Title, req.MonthlyBudget, q.Initial, q.Daily, id,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "修改规则失败")
		return
	}
	if cur.Strict {
		notifyRuleChange(id, me, currentAuth(r).Account, req.Title, strings.Join(changes, "；"))
	}

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleSetStrict 开启或和平退出严格模式；变化会通知当前监督者。
func handleSetStrict(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		writeError(w, http.StatusConflict, "合约已结束，不能修改规则")
		return
	}
	if cur.Strict != req.Enabled {
		if _, err := db.Exec("UPDATE contracts SET strict = ? WHERE id = ?", req.Enabled, id); err != nil {
			writeError(w, http.StatusInternalServerError, "修改严格模式失败")
			return
		}
		actor := currentAuth(r).Account
		if actor == "" {
			actor = "对方"
		}
		if req.Enabled {
			insertContractEvent(id, "strict_enabled", "", "开启严格模式")
			notifyContractSupervisors(id, me, "contract_rule_changed",
				fmt.Sprintf("%s 开启了合约「%s」的严格模式", actor, cur.Title))
		} else {
			insertContractEvent(id, "strict_exit", "", "退出严格模式")
			notifyContractSupervisors(id, me, "contract_strict_exit",
				fmt.Sprintf("%s 退出了合约「%s」的严格模式", actor, cur.Title))
		}
	}

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleUseExtension 只延后提交截止日，不改变合约周期与日历。
func handleUseExtension(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		writeError(w, http.StatusConflict, "合约已结束，不能延期")
		return
	}
	if cur.ExtendedUntil.Valid {
		writeError(w, http.StatusConflict, "已经使用过延期")
		return
	}

	endDate := cur.StartDate.AddDate(0, 0, cur.PeriodDays-1)
	today := todayDate()
	if !today.After(endDate) {
		writeError(w, http.StatusBadRequest, "合约还没到提交截止日")
		return
	}
	if int(today.Sub(endDate).Hours()/24) >= 7 {
		writeError(w, http.StatusBadRequest, "已超过 7 天，不能使用延期")
		return
	}

	deadline := today.AddDate(0, 0, 7)
	if _, err := db.Exec(
		"UPDATE contracts SET extended_due_date = ? WHERE id = ?", deadline.Format("2006-01-02"), id,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "延期失败")
		return
	}

	actor := currentAuth(r).Account
	if actor == "" {
		actor = "对方"
	}
	insertContractEvent(id, "extension_used", "", "提交截止日延期至 "+deadline.Format("2006-01-02"))
	notifyContractSupervisors(id, me, "contract_extended", fmt.Sprintf(
		"%s 把合约「%s」的提交截止日延期到 %s", actor, cur.Title, deadline.Format("2006-01-02"),
	))

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeJSON(w, http.StatusOK, view)
}
