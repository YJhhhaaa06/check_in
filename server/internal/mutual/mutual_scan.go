package mutual

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"checkin/internal/notify"
	"checkin/internal/platform"
	"checkin/internal/quota"
)

const mutualDefaultInterval = 5 * time.Minute

// startMutualLoop 定时处理审批超时、最后确认日提醒与互相监督关系自动结束。
func StartMutualLoop() {
	scanMutual()

	interval := mutualDefaultInterval
	if v := os.Getenv("MUTUAL_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			interval = d
		}
	}
	ticker := time.NewTicker(interval)
	for range ticker.C {
		scanMutual()
	}
}

func scanMutual() {
	if err := expireTimedOutCheckins(); err != nil {
		log.Printf("处理超时打卡失败: %v", err)
	}
	if err := sendApprovalReminders(); err != nil {
		log.Printf("发送审批提醒失败: %v", err)
	}
	if err := autoEndMutualRelations(); err != nil {
		log.Printf("自动结束互相监督失败: %v", err)
	}
}

// expireTimedOutCheckins 把超过 D+2 仍未处理的 pending 置为 expired，并通知本人。
func expireTimedOutCheckins() error {
	today := platform.TodayDate()
	cutoff := PendingCutoffDate(today).Format("2006-01-02")
	rows, err := platform.DB.Query(
		`SELECT id, contract_id, checkin_date, goal_key
		   FROM checkins
		  WHERE status = ? AND checkin_date < ?
		  ORDER BY contract_id, checkin_date, id`,
		quota.CheckinPending, cutoff,
	)
	if err != nil {
		return err
	}

	type groupKey struct {
		contractID int64
		date       string
	}
	type row struct {
		id      int64
		goalKey string
	}
	order := make([]groupKey, 0)
	grouped := make(map[groupKey][]row)
	dates := make(map[groupKey]time.Time)
	for rows.Next() {
		var id, contractID int64
		var checkinDate time.Time
		var goalKey string
		if err := rows.Scan(&id, &contractID, &checkinDate, &goalKey); err != nil {
			rows.Close()
			return err
		}
		k := groupKey{contractID, checkinDate.Format("2006-01-02")}
		if _, ok := grouped[k]; !ok {
			order = append(order, k)
			dates[k] = checkinDate
		}
		grouped[k] = append(grouped[k], row{id, goalKey})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, k := range order {
		// 逐条带状态条件更新，只对真正被置为失效的打卡发通知，避免与并发审批竞态。
		affected := make([]row, 0, len(grouped[k]))
		for _, it := range grouped[k] {
			res, err := platform.DB.Exec(
				"UPDATE checkins SET status = ? WHERE id = ? AND status = ?",
				quota.CheckinExpired, it.id, quota.CheckinPending,
			)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				affected = append(affected, it)
			}
		}
		if len(affected) == 0 {
			continue
		}

		info, err := LoadMutualContractInfo(platform.DB, k.contractID)
		if err != nil {
			continue
		}
		names, err := loadGoalNames(k.contractID)
		if err != nil {
			continue
		}
		goalNames := make([]string, 0, len(affected))
		for _, it := range affected {
			name := names[it.goalKey]
			if name == "" {
				name = it.goalKey
			}
			goalNames = append(goalNames, name)
		}
		date := dates[k]
		body := fmt.Sprintf(
			"你在合约「%s」%s 提交的 %d 个目标超时未确认，已失效：%s。",
			info.Title, date.Format("2006-01-02"), len(goalNames), strings.Join(goalNames, "、"),
		)
		notify.CreateNotification(info.UserID, "checkin_expired", notify.SeverityWarn, 0, k.contractID, body)
	}
	return nil
}

// sendApprovalReminders 在最后确认日（D+2）提醒审批人一次。
func sendApprovalReminders() error {
	today := platform.TodayDate()
	lastDay := today.Format("2006-01-02")
	targetDate := today.AddDate(0, 0, -checkinApprovalExtraDays)

	rows, err := platform.DB.Query(
		`SELECT id, contract_id, approver_id, goal_key
		   FROM checkins
		  WHERE status = ? AND checkin_date = ? AND reminder_sent_at IS NULL
		  ORDER BY contract_id, approver_id, id`,
		quota.CheckinPending, targetDate.Format("2006-01-02"),
	)
	if err != nil {
		return err
	}

	type groupKey struct {
		contractID int64
		approverID int64
	}
	type row struct {
		id      int64
		goalKey string
	}
	order := make([]groupKey, 0)
	grouped := make(map[groupKey][]row)
	for rows.Next() {
		var id, contractID, approverID int64
		var goalKey string
		if err := rows.Scan(&id, &contractID, &approverID, &goalKey); err != nil {
			rows.Close()
			return err
		}
		k := groupKey{contractID, approverID}
		if _, ok := grouped[k]; !ok {
			order = append(order, k)
		}
		grouped[k] = append(grouped[k], row{id, goalKey})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	nowUTC := platform.UTCNowString()
	for _, k := range order {
		// 只对仍处于 pending 且未提醒过的打卡写提醒标记，避免与并发审批竞态。
		affected := make([]row, 0, len(grouped[k]))
		for _, it := range grouped[k] {
			res, err := platform.DB.Exec(
				`UPDATE checkins SET reminder_sent_at = ?
				  WHERE id = ? AND status = ? AND reminder_sent_at IS NULL`,
				nowUTC, it.id, quota.CheckinPending,
			)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				affected = append(affected, it)
			}
		}
		if len(affected) == 0 || k.approverID <= 0 {
			continue
		}
		info, err := LoadMutualContractInfo(platform.DB, k.contractID)
		if err != nil {
			continue
		}
		names, err := loadGoalNames(k.contractID)
		if err != nil {
			continue
		}
		goalNames := make([]string, 0, len(affected))
		for _, it := range affected {
			name := names[it.goalKey]
			if name == "" {
				name = it.goalKey
			}
			goalNames = append(goalNames, name)
		}
		body := fmt.Sprintf(
			"今天是合约「%s」%s 打卡的最后确认日（%s），你还有 %d 个目标待确认：%s。过期将自动失效。",
			info.Title, targetDate.Format("2006-01-02"), lastDay, len(goalNames), strings.Join(goalNames, "、"),
		)
		notify.CreateNotification(k.approverID, "checkin_pending_reminder", notify.SeverityWarn, info.UserID, k.contractID, body)
	}
	return nil
}

func contractEndReason(c *mutualContractInfo) string {
	switch c.Status {
	case "failed":
		return MutualReasonFailed
	case "abandoned":
		return MutualReasonAbandoned
	case "settled":
		return MutualReasonSettled
	default:
		return mutualReasonContractEnded
	}
}

// autoEndMutualRelations 处理周期结束、合约退出/认输/结算后仍未结束的关系，并清理失效邀请。
func autoEndMutualRelations() error {
	today := platform.TodayDate()

	rows, err := platform.DB.Query(
		"SELECT "+MutualSelect+" FROM mutual_supervisions WHERE status = ? ORDER BY id",
		MutualStatusActive,
	)
	if err != nil {
		return err
	}
	activeList := make([]*MutualRelation, 0)
	for rows.Next() {
		rel, err := ScanMutualRelation(rows)
		if err != nil {
			rows.Close()
			return err
		}
		activeList = append(activeList, rel)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, rel := range activeList {
		a, err := LoadMutualContractInfo(platform.DB, rel.ContractAID)
		if err != nil {
			continue
		}
		b, err := LoadMutualContractInfo(platform.DB, rel.ContractBID)
		if err != nil {
			continue
		}
		endA, endedA := a.mutualActiveEnd(today)
		endB, endedB := b.mutualActiveEnd(today)
		if !endedA && !endedB {
			continue
		}
		effectiveTo := endA
		if !endedA {
			effectiveTo = endB
		} else if endedB && endB.Before(endA) {
			effectiveTo = endB
		}
		if _, err := platform.DB.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, effective_to = ?, ended_at = CURRENT_TIMESTAMP, end_reason = ?
			  WHERE id = ? AND status = ?`,
			MutualStatusEnded, effectiveTo.Format("2006-01-02"), mutualReasonContractEnded, rel.ID, MutualStatusActive,
		); err != nil {
			return err
		}
		if endedA && b.stillRunning(today) {
			NotifyMutualEnded(b.UserID, a.UserID, b.ID, a.Account, a.Title,
				contractEndReason(a), effectiveTo, today)
		}
		if endedB && a.stillRunning(today) {
			NotifyMutualEnded(a.UserID, b.UserID, a.ID, b.Account, b.Title,
				contractEndReason(b), effectiveTo, today)
		}
	}

	// 清理因合约结束或不再满足开启条件而失效的挂起邀请。
	pendingRows, err := platform.DB.Query(
		"SELECT "+MutualSelect+" FROM mutual_supervisions WHERE status = ? ORDER BY id",
		MutualStatusPending,
	)
	if err != nil {
		return err
	}
	pendingList := make([]*MutualRelation, 0)
	for pendingRows.Next() {
		rel, err := ScanMutualRelation(pendingRows)
		if err != nil {
			pendingRows.Close()
			return err
		}
		pendingList = append(pendingList, rel)
	}
	if err := pendingRows.Err(); err != nil {
		pendingRows.Close()
		return err
	}
	pendingRows.Close()

	tomorrow := today.AddDate(0, 0, 1)
	for _, rel := range pendingList {
		a, err := LoadMutualContractInfo(platform.DB, rel.ContractAID)
		if err != nil {
			continue
		}
		b, err := LoadMutualContractInfo(platform.DB, rel.ContractBID)
		if err != nil {
			continue
		}
		if mutualEligibilityMessage(a, today) == "" && mutualEligibilityMessage(b, today) == "" &&
			!a.periodEnd().Before(tomorrow) && !b.periodEnd().Before(tomorrow) {
			continue
		}
		if _, err := platform.DB.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, ended_at = CURRENT_TIMESTAMP, end_reason = ?
			  WHERE id = ? AND status = ?`,
			MutualStatusCancelled, mutualReasonContractEnded, rel.ID, MutualStatusPending,
		); err != nil {
			return err
		}
		// 一方合约失效时，通知另一方（若其合约仍在进行中）。
		if mutualEligibilityMessage(a, today) != "" && b.stillRunning(today) {
			notify.CreateNotification(b.UserID, "mutual_cancelled", notify.SeverityInfo, a.UserID, b.ID,
				fmt.Sprintf("%s 的合约「%s」已无法开启互相监督，邀请已取消。", notify.ActorText(a.Account), a.Title))
		} else if mutualEligibilityMessage(b, today) != "" && a.stillRunning(today) {
			notify.CreateNotification(a.UserID, "mutual_cancelled", notify.SeverityInfo, b.UserID, a.ID,
				fmt.Sprintf("%s 的合约「%s」已无法开启互相监督，邀请已取消。", notify.ActorText(b.Account), b.Title))
		}
	}
	return nil
}
