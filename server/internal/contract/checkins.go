package contract

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"checkin/internal/auth"
	"checkin/internal/mutual"
	"checkin/internal/platform"
	quotapkg "checkin/internal/quota"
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
	err := platform.DB.QueryRow(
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
	today := platform.TodayDate()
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
// 在互相监督有效期内提交会进入 pending，由对方确认后才解锁额度；
// 被拒绝的目标当天可以重新提交，回到 pending。
func HandleCheckin(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	var req struct {
		GoalKeys []string `json:"goalKeys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(req.GoalKeys) == 0 {
		platform.WriteError(w, http.StatusBadRequest, "请选择要打卡的目标")
		return
	}

	if _, _, status, msg, err := activeContractPeriod(me, id); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	} else if msg != "" {
		platform.WriteError(w, status, msg)
		return
	}

	var contractStatus string
	if err := platform.DB.QueryRow("SELECT status FROM contracts WHERE id = ? AND user_id = ?", id, me).Scan(&contractStatus); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}

	goals, err := quotapkg.LoadGoals(id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取目标失败")
		return
	}
	today := platform.TodayDate()
	quota := make(map[string]int64)
	for _, g := range quotapkg.GoalsOn(goals, today) {
		quota[g.Key] = g.Quota
	}

	approvalRequired, approverID, err := mutual.CheckinApprovalRequired(id, contractStatus, today)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取互相监督关系失败")
		return
	}

	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "打卡失败")
		return
	}
	defer tx.Rollback()

	type existingCheckin struct {
		ID     int64
		Status string
	}
	existing := make(map[string]existingCheckin)
	rows, err := tx.Query(
		`SELECT id, goal_key, status FROM checkins
		  WHERE contract_id = ? AND checkin_date = ? FOR UPDATE`,
		id, today.Format("2006-01-02"),
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取打卡失败")
		return
	}
	for rows.Next() {
		var row existingCheckin
		var key string
		if err := rows.Scan(&row.ID, &key, &row.Status); err != nil {
			rows.Close()
			platform.WriteError(w, http.StatusInternalServerError, "读取打卡失败")
			return
		}
		existing[key] = row
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		platform.WriteError(w, http.StatusInternalServerError, "读取打卡失败")
		return
	}
	rows.Close()

	nowUTC := platform.UTCNowString()
	changedPending := false
	processed := make(map[string]bool, len(req.GoalKeys))
	for _, key := range req.GoalKeys {
		if processed[key] {
			continue
		}
		processed[key] = true
		q, ok := quota[key]
		if !ok {
			continue
		}
		cur, exists := existing[key]
		if !exists {
			if approvalRequired {
				res, err := tx.Exec(
					`INSERT IGNORE INTO checkins
					        (contract_id, goal_key, checkin_date, quota, status, approver_id,
					         submitted_at, decided_at, decided_by, resubmit_count, reminder_sent_at)
					 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL, 0, NULL)`,
					id, key, today.Format("2006-01-02"), q, quotapkg.CheckinPending, approverID, nowUTC,
				)
				if err != nil {
					platform.WriteError(w, http.StatusInternalServerError, "打卡失败")
					return
				}
				if n, _ := res.RowsAffected(); n > 0 {
					changedPending = true
				}
			} else {
				if _, err := tx.Exec(
					`INSERT IGNORE INTO checkins
					        (contract_id, goal_key, checkin_date, quota, status, approver_id,
					         submitted_at, decided_at, decided_by, resubmit_count, reminder_sent_at)
					 VALUES (?, ?, ?, ?, ?, NULL, ?, ?, NULL, 0, NULL)`,
					id, key, today.Format("2006-01-02"), q, quotapkg.CheckinApproved, nowUTC, nowUTC,
				); err != nil {
					platform.WriteError(w, http.StatusInternalServerError, "打卡失败")
					return
				}
			}
			continue
		}
		if cur.Status != quotapkg.CheckinRejected {
			continue // 待确认或已确认的目标幂等忽略
		}
		if approvalRequired {
			res, err := tx.Exec(
				`UPDATE checkins
				    SET status = ?, approver_id = ?, submitted_at = ?, decided_at = NULL,
				        decided_by = NULL, resubmit_count = resubmit_count + 1, reminder_sent_at = NULL
				  WHERE id = ? AND status = ?`,
				quotapkg.CheckinPending, approverID, nowUTC, cur.ID, quotapkg.CheckinRejected,
			)
			if err != nil {
				platform.WriteError(w, http.StatusInternalServerError, "重新提交打卡失败")
				return
			}
			if n, _ := res.RowsAffected(); n > 0 {
				changedPending = true
			}
		} else {
			if _, err := tx.Exec(
				`UPDATE checkins
				    SET status = ?, approver_id = NULL, submitted_at = ?, decided_at = ?,
				        decided_by = NULL, resubmit_count = resubmit_count + 1, reminder_sent_at = NULL
				  WHERE id = ? AND status = ?`,
				quotapkg.CheckinApproved, nowUTC, nowUTC, cur.ID, quotapkg.CheckinRejected,
			); err != nil {
				platform.WriteError(w, http.StatusInternalServerError, "重新提交打卡失败")
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "打卡失败")
		return
	}

	if changedPending && approverID > 0 {
		title := ""
		if c, err := mutual.LoadMutualContractInfo(platform.DB, id); err == nil {
			title = c.Title
		}
		mutual.NotifyCheckinPending(me, approverID, id, auth.CurrentAuth(r).Account, title, today)
	}

	view, err := loadContractView(me, id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, view)
}

// handleCancelCheckin 允许撤销今天的勾选，历史日期永远不可改。
// 已审批通过的打卡不可撤回；待确认/被拒绝的打卡当天仍可取消。
func HandleCancelCheckin(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	key := r.PathValue("key")
	if key == "" {
		platform.WriteError(w, http.StatusBadRequest, "目标无效")
		return
	}

	if _, _, status, msg, err := activeContractPeriod(me, id); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	} else if msg != "" {
		platform.WriteError(w, status, msg)
		return
	}

	today := platform.TodayDate()
	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤销打卡失败")
		return
	}
	defer tx.Rollback()

	var checkinID int64
	var checkinStatus string
	var approverID sql.NullInt64
	err = tx.QueryRow(
		`SELECT id, status, approver_id FROM checkins
		  WHERE contract_id = ? AND goal_key = ? AND checkin_date = ? FOR UPDATE`,
		id, key, today.Format("2006-01-02"),
	).Scan(&checkinID, &checkinStatus, &approverID)
	if err == sql.ErrNoRows {
		_ = tx.Rollback()
		view, verr := loadContractView(me, id)
		if verr != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
			return
		}
		platform.WriteJSON(w, http.StatusOK, view)
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取打卡失败")
		return
	}
	if checkinStatus == quotapkg.CheckinApproved && approverID.Valid {
		platform.WriteError(w, http.StatusConflict, "已确认的打卡不能撤回")
		return
	}

	if _, err := tx.Exec("DELETE FROM checkins WHERE id = ?", checkinID); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤销打卡失败")
		return
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤销打卡失败")
		return
	}

	if checkinStatus == quotapkg.CheckinPending && approverID.Valid {
		title := ""
		if c, err := mutual.LoadMutualContractInfo(platform.DB, id); err == nil {
			title = c.Title
		}
		mutual.RefreshCheckinPendingAfterCancel(me, approverID.Int64, id, auth.CurrentAuth(r).Account, title, today)
	}

	view, err := loadContractView(me, id)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, view)
}
