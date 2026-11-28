package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type budgetView struct {
	MonthlyBudget int64 `json:"monthlyBudget"`
	Allocated     int64 `json:"allocated"`
	Remaining     int64 `json:"remaining"`
}

func loadBudget(userID int64) (*budgetView, error) {
	var total int64
	if err := db.QueryRow("SELECT monthly_budget FROM users WHERE id = ?", userID).Scan(&total); err != nil {
		return nil, err
	}
	var allocated int64
	if err := db.QueryRow(
		"SELECT COALESCE(SUM(monthly_budget),0) FROM contracts WHERE user_id = ? AND status = 'active'",
		userID,
	).Scan(&allocated); err != nil {
		return nil, err
	}
	remaining := total - allocated
	if remaining < 0 {
		remaining = 0
	}
	return &budgetView{MonthlyBudget: total, Allocated: allocated, Remaining: remaining}, nil
}

// allocationError 返回空字符串表示可以分配；error 只表示数据库错误。
func allocationError(userID, oldBudget, newBudget int64) (string, error) {
	var total int64
	if err := db.QueryRow("SELECT monthly_budget FROM users WHERE id = ?", userID).Scan(&total); err != nil {
		return "", err
	}
	if total <= 0 {
		return "请先设置月度总预算", nil
	}
	var allocated int64
	if err := db.QueryRow(
		"SELECT COALESCE(SUM(monthly_budget),0) FROM contracts WHERE user_id = ? AND status = 'active'",
		userID,
	).Scan(&allocated); err != nil {
		return "", err
	}
	available := total - allocated + oldBudget
	if newBudget > available {
		return fmt.Sprintf("超出月度总预算，最多还能分配 ¥%s", moneyText(available)), nil
	}
	return "", nil
}

func handleGetBudget(w http.ResponseWriter, r *http.Request) {
	b, err := loadBudget(currentUser(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取预算失败")
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func handleSetBudget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MonthlyBudget int64 `json:"monthlyBudget"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.MonthlyBudget <= 0 {
		writeError(w, http.StatusBadRequest, "月度总预算必须大于 0")
		return
	}

	me := currentUser(r)
	b, err := loadBudget(me)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取预算失败")
		return
	}
	if req.MonthlyBudget < b.Allocated {
		writeError(w, http.StatusBadRequest,
			fmt.Sprintf("总预算不能低于已分配额度 ¥%s", moneyText(b.Allocated)))
		return
	}
	if _, err := db.Exec(
		"UPDATE users SET monthly_budget = ? WHERE id = ?", req.MonthlyBudget, me,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "保存预算失败")
		return
	}
	writeJSON(w, http.StatusOK, budgetView{
		MonthlyBudget: req.MonthlyBudget,
		Allocated:     b.Allocated,
		Remaining:     req.MonthlyBudget - b.Allocated,
	})
}
