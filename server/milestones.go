package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"time"
)

const milestoneDefaultInterval = 5 * time.Minute

// submissionState 由合约周期与截止日推导「待对账 / 逾期 / 未提交 / 未提交违约」。
func submissionState(status string, endDate, dueDate, today time.Time) string {
	switch status {
	case "settled":
		return "settled"
	case "abandoned":
		return "abandoned"
	case "failed":
		return "failed"
	}
	if today.Before(endDate) {
		return "active"
	}
	days := int(today.Sub(dueDate).Hours() / 24)
	switch {
	case days < 3:
		return "due"
	case days < 7:
		return "overdue"
	case days < 14:
		return "missing"
	default:
		return "defaulted"
	}
}

type milestoneContract struct {
	ID            int64
	OwnerID       int64
	OwnerAccount  string
	Title         string
	StartDate     time.Time
	PeriodDays    int
	ExtendedUntil sql.NullTime
}

// startMilestoneLoop 启动时先扫一次，之后按间隔扫描；测试可用 MILESTONE_INTERVAL=2s 加速。
func startMilestoneLoop() {
	scanMilestones()

	interval := milestoneDefaultInterval
	if v := os.Getenv("MILESTONE_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			interval = d
		}
	}
	ticker := time.NewTicker(interval)
	for range ticker.C {
		scanMilestones()
	}
}

func scanMilestones() {
	rows, err := db.Query(
		`SELECT c.id, c.user_id, COALESCE(u.account, ''), c.title,
		        c.start_date, c.period_days, c.extended_due_date
		   FROM contracts c JOIN users u ON u.id = c.user_id
		  WHERE c.status = 'active'`,
	)
	if err != nil {
		log.Printf("扫描合约里程碑失败: %v", err)
		return
	}

	list := make([]milestoneContract, 0)
	for rows.Next() {
		var m milestoneContract
		if err := rows.Scan(
			&m.ID, &m.OwnerID, &m.OwnerAccount, &m.Title,
			&m.StartDate, &m.PeriodDays, &m.ExtendedUntil,
		); err != nil {
			log.Printf("扫描合约里程碑失败: %v", err)
			rows.Close()
			return
		}
		list = append(list, m)
	}
	if err := rows.Err(); err != nil {
		log.Printf("扫描合约里程碑失败: %v", err)
	}
	rows.Close()

	today := todayDate()
	for _, m := range list {
		endDate := m.StartDate.AddDate(0, 0, m.PeriodDays-1)
		dueDate := endDate
		if m.ExtendedUntil.Valid {
			dueDate = m.ExtendedUntil.Time
		}
		state := submissionState("active", endDate, dueDate, today)
		switch state {
		case "due", "overdue", "missing", "defaulted":
			ensureMilestoneEvent(m, state)
		}
	}
}

// ensureMilestoneEvent 用 (contract_id, dedupe_key) 保证每个里程碑只通知一次。
func ensureMilestoneEvent(m milestoneContract, state string) {
	res, err := db.Exec(
		`INSERT IGNORE INTO contract_events (contract_id, type, dedupe_key, detail)
		 VALUES (?, ?, ?, ?)`,
		m.ID, state, state, milestoneDetail(state),
	)
	if err != nil {
		log.Printf("写入合约事件失败: %v", err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return
	}

	createNotification(
		m.OwnerID, "contract_"+state, milestoneSeverity(state), 0, m.ID,
		fmt.Sprintf("你的合约「%s」%s", m.Title, milestoneOwnerText(state)),
	)

	if state != "missing" && state != "defaulted" {
		return
	}
	rows, err := db.Query("SELECT user_id FROM contract_shares WHERE contract_id = ?", m.ID)
	if err != nil {
		log.Printf("读取监督者失败: %v", err)
		return
	}
	defer rows.Close()

	actor := m.OwnerAccount
	if actor == "" {
		actor = "对方"
	}
	body := fmt.Sprintf("%s 的「%s」%s", actor, m.Title, milestoneSupervisorText(state))
	pledgeVersion := 0
	if state == "defaulted" {
		pledgeVersion = latestPledgeImageVersion(m.ID)
	}
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			log.Printf("读取监督者失败: %v", err)
			return
		}
		createNotificationWithPledge(userID, "contract_"+state, milestoneSeverity(state), 0, m.ID, body, pledgeVersion)
	}
}

func milestoneDetail(state string) string {
	switch state {
	case "due":
		return "合约到期，等待提交对账"
	case "overdue":
		return "D+3 逾期提醒"
	case "missing":
		return "D+7 未提交，监督者可见"
	case "defaulted":
		return "D+14 未提交违约"
	default:
		return state
	}
}

func milestoneOwnerText(state string) string {
	switch state {
	case "due":
		return "已到期，请提交对账"
	case "overdue":
		return "已逾期 3 天，请尽快提交对账"
	case "missing":
		return "已超过 7 天未提交，监督者已经能看到"
	case "defaulted":
		return "已超过 14 天未提交，视为未提交违约"
	default:
		return state
	}
}

func milestoneSupervisorText(state string) string {
	switch state {
	case "missing":
		return "已超过 7 天未提交对账"
	case "defaulted":
		return "已超过 14 天未提交，视为违约"
	default:
		return milestoneOwnerText(state)
	}
}

// milestoneSeverity 只有未提交违约算 critical；D+3、D+7 只是提醒。
func milestoneSeverity(state string) string {
	switch state {
	case "defaulted":
		return severityCritical
	case "overdue", "missing":
		return severityWarn
	default:
		return severityInfo
	}
}
