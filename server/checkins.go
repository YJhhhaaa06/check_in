package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// checkinStatusAllowed 判断合约状态是否允许今天打卡。
func checkinStatusAllowed(status string, abandoned sql.NullTime, today time.Time) (bool, string) {
	switch status {
	case "active":
		return true, ""
	case "failed":
		// 认输后仍可继续打卡；若已提前退出，从退出次日起不再允许。
		if abandoned.Valid && today.After(abandoned.Time) {
			return false, "合约已提前退出，无法打卡"
		}
		return true, ""
	case "abandoned":
		// 和平退出的当天仍是最后一天，允许完成或撤销今天的打卡。
		if !abandoned.Valid || !today.Equal(abandoned.Time) {
			return false, "合约已结束，无法打卡"
		}
		return true, ""
	default:
		return false, "合约已结束，无法打卡"
	}
}

// activeContractPeriod 确认合约属于当前用户、可打卡，并返回周期。
func activeContractPeriod(userID, contractID int64) (time.Time, time.Time, int, string, error) {
	var start time.Time
	var days int
	var status string
	var abandoned sql.NullTime
	err := db.QueryRow(
		"SELECT start_date, period_days, status, abandoned_on FROM contracts WHERE id = ? AND user_id = ?",
		contractID, userID,
	).Scan(&start, &days, &status, &abandoned)
	if err == sql.ErrNoRows {
		return time.Time{}, time.Time{}, http.StatusNotFound, "合约不存在", nil
	}
	if err != nil {
		return time.Time{}, time.Time{}, 0, "", err
	}
	end := start.AddDate(0, 0, days-1)
	today := todayDate()
	if ok, msg := checkinStatusAllowed(status, abandoned, today); !ok {
		return start, end, http.StatusConflict, msg, nil
	}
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
