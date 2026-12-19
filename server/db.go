package main

import (
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

//go:embed schema.sql
var schemaSQL string

var db *sql.DB

// dsn 拼接 MySQL 连接串，参数全部可用环境变量覆盖。
func dsn(withDB bool) string {
	params := "?parseTime=true&charset=utf8mb4&loc=Local&multiStatements=true"
	if !withDB {
		return fmt.Sprintf("%s:%s@tcp(%s)/%s",
			envOr("DB_USER", "root"),
			envOr("DB_PASS", "ROOT123"),
			envOr("DB_ADDR", "127.0.0.1:3307"),
			params,
		)
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/%s%s",
		envOr("DB_USER", "root"),
		envOr("DB_PASS", "ROOT123"),
		envOr("DB_ADDR", "127.0.0.1:3307"),
		envOr("DB_NAME", "checkin"),
		params,
	)
}

func initDB() error {
	boot, err := sql.Open("mysql", dsn(false))
	if err != nil {
		return fmt.Errorf("打开连接: %w", err)
	}
	defer boot.Close()

	name := envOr("DB_NAME", "checkin")
	if _, err = boot.Exec("CREATE DATABASE IF NOT EXISTS `" + name + "` DEFAULT CHARACTER SET utf8mb4"); err != nil {
		return fmt.Errorf("建库 %s: %w", name, err)
	}

	db, err = sql.Open("mysql", dsn(true))
	if err != nil {
		return fmt.Errorf("连接 %s: %w", name, err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(time.Hour)

	if err = db.Ping(); err != nil {
		return fmt.Errorf("ping %s: %w", name, err)
	}

	if _, err = db.Exec(schemaSQL); err != nil {
		return fmt.Errorf("建表: %w", err)
	}
	if err = migrate(); err != nil {
		return fmt.Errorf("迁移: %w", err)
	}
	return nil
}

// migrate 为已有库补齐 schema.sql 新增的列与索引；新库由 schema.sql 直接建好。
func migrate() error {
	if err := ensureColumn("users", "account",
		"ALTER TABLE users ADD COLUMN account VARCHAR(128) NULL "+
			"COMMENT '邮箱格式的应用内账号，仅用于登录与好友查找' AFTER owner_key"); err != nil {
		return err
	}
	if err := ensureColumn("users", "password_hash",
		"ALTER TABLE users ADD COLUMN password_hash VARCHAR(255) NOT NULL DEFAULT '' AFTER account"); err != nil {
		return err
	}
	if err := ensureColumn("users", "monthly_budget",
		"ALTER TABLE users ADD COLUMN monthly_budget BIGINT NOT NULL DEFAULT 0 AFTER name"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "strict",
		"ALTER TABLE contracts ADD COLUMN strict TINYINT(1) NOT NULL DEFAULT 0 AFTER status"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "extended_due_date",
		"ALTER TABLE contracts ADD COLUMN extended_due_date DATE NULL AFTER strict"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "abandoned_on",
		"ALTER TABLE contracts ADD COLUMN abandoned_on DATE NULL AFTER extended_due_date"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "failed_on",
		"ALTER TABLE contracts ADD COLUMN failed_on DATE NULL AFTER abandoned_on"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "failed_spent",
		"ALTER TABLE contracts ADD COLUMN failed_spent BIGINT NULL AFTER failed_on"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "failed_unlocked",
		"ALTER TABLE contracts ADD COLUMN failed_unlocked BIGINT NULL AFTER failed_spent"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "failed_total_quota",
		"ALTER TABLE contracts ADD COLUMN failed_total_quota BIGINT NULL AFTER failed_unlocked"); err != nil {
		return err
	}
	if err := ensureColumn("contracts", "failed_ceiling",
		"ALTER TABLE contracts ADD COLUMN failed_ceiling BIGINT NULL AFTER failed_total_quota"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "status",
		"ALTER TABLE checkins ADD COLUMN status VARCHAR(16) NOT NULL DEFAULT 'approved' "+
			"COMMENT 'approved/pending/rejected/expired' AFTER quota"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "approver_id",
		"ALTER TABLE checkins ADD COLUMN approver_id BIGINT UNSIGNED NULL "+
			"COMMENT '待确认时的审批人；关系结束后仍按此鉴权' AFTER status"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "submitted_at",
		"ALTER TABLE checkins ADD COLUMN submitted_at DATETIME NULL "+
			"COMMENT '最近一次提交时间（UTC）' AFTER approver_id"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "decided_at",
		"ALTER TABLE checkins ADD COLUMN decided_at DATETIME NULL "+
			"COMMENT '最近一次审批决定时间（UTC）' AFTER submitted_at"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "decided_by",
		"ALTER TABLE checkins ADD COLUMN decided_by BIGINT UNSIGNED NULL AFTER decided_at"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "resubmit_count",
		"ALTER TABLE checkins ADD COLUMN resubmit_count INT NOT NULL DEFAULT 0 "+
			"COMMENT '被拒绝后重新提交的次数' AFTER decided_by"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "reminder_sent_at",
		"ALTER TABLE checkins ADD COLUMN reminder_sent_at DATETIME NULL "+
			"COMMENT '最后确认日提醒发送时间（UTC）' AFTER resubmit_count"); err != nil {
		return err
	}
	if err := ensureIndex("checkins", "idx_approver_status",
		"ALTER TABLE checkins ADD KEY idx_approver_status (approver_id, status)"); err != nil {
		return err
	}

	if err := ensureIndex("users", "uk_account",
		"ALTER TABLE users ADD UNIQUE KEY uk_account (account)"); err != nil {
		return err
	}
	if err := migrateNotifications(); err != nil {
		return err
	}
	if err := migrateToGoals(); err != nil {
		return err
	}
	if err := archiveOverlappingContracts(); err != nil {
		return err
	}
	return backfillBudgets()
}

// migrateToGoals 把「一个合约=一个目标」的旧结构升级成目标版本表：
// 每个旧合约补一条单目标版本，旧打卡补上 goal_key 与额度快照。
func migrateToGoals() error {
	legacy, err := columnExists("contracts", "daily_unlock")
	if err != nil {
		return err
	}
	if legacy {
		if _, err := db.Exec(
			`INSERT INTO contract_goals
			        (contract_id, goal_key, name, daily_quota, effective_from, effective_to)
			 SELECT c.id, SUBSTRING(MD5(CONCAT(c.id, '-', c.title)), 1, 12),
			        c.title, c.daily_unlock, c.start_date, NULL
			   FROM contracts c
			  WHERE c.daily_unlock > 0
			    AND NOT EXISTS (SELECT 1 FROM contract_goals g WHERE g.contract_id = c.id)`,
		); err != nil {
			return err
		}
	}

	if err := ensureColumn("checkins", "goal_key",
		"ALTER TABLE checkins ADD COLUMN goal_key CHAR(12) NOT NULL DEFAULT '' AFTER contract_id"); err != nil {
		return err
	}
	if err := ensureColumn("checkins", "quota",
		"ALTER TABLE checkins ADD COLUMN quota BIGINT NOT NULL DEFAULT 0 AFTER checkin_date"); err != nil {
		return err
	}
	if _, err := db.Exec(
		`UPDATE checkins ck
		   JOIN contract_goals g ON g.contract_id = ck.contract_id
		    SET ck.goal_key = g.goal_key, ck.quota = g.daily_quota
		  WHERE ck.goal_key = ''`,
	); err != nil {
		return err
	}
	if err := dropIndexIfExists("checkins", "uk_contract_date"); err != nil {
		return err
	}
	if err := ensureIndex("checkins", "uk_contract_goal_date",
		"ALTER TABLE checkins ADD UNIQUE KEY uk_contract_goal_date (contract_id, goal_key, checkin_date)"); err != nil {
		return err
	}

	if err := dropColumnIfExists("contracts", "monthly_budget"); err != nil {
		return err
	}
	return dropColumnIfExists("contracts", "daily_unlock")
}

// migrateNotifications 为通知表补上会话所需的列：severity、rule_kind 与自然日。
// severity 只在首次新增时按类型回填；历史对账结果没有单独落库，无法还原，一律算 info。
func migrateNotifications() error {
	added := false
	if ok, err := columnExists("notifications", "severity"); err != nil {
		return err
	} else if !ok {
		if err := ensureColumn("notifications", "severity",
			"ALTER TABLE notifications ADD COLUMN severity VARCHAR(16) NOT NULL DEFAULT 'info' AFTER type"); err != nil {
			return err
		}
		added = true
	}
	if err := ensureColumn("notifications", "rule_kind",
		"ALTER TABLE notifications ADD COLUMN rule_kind VARCHAR(24) NULL AFTER contract_id"); err != nil {
		return err
	}
	if err := ensureColumn("notifications", "day",
		"ALTER TABLE notifications ADD COLUMN day DATE NULL AFTER rule_kind"); err != nil {
		return err
	}
	if err := ensureColumn("notifications", "pledge_version",
		"ALTER TABLE notifications ADD COLUMN pledge_version INT UNSIGNED NULL AFTER day"); err != nil {
		return err
	}
	if _, err := db.Exec("UPDATE notifications SET day = DATE(created_at) WHERE day IS NULL"); err != nil {
		return err
	}
	if err := widenNotificationBody(); err != nil {
		return err
	}

	// 上一版按天合并留下的列与索引，改成单条消息 + 会话后不再需要。
	for _, column := range []string{"group_key", "item_count", "counts", "last_detail"} {
		if err := dropColumnIfExists("notifications", column); err != nil {
			return err
		}
	}
	if err := dropIndexIfExists("notifications", "idx_user_group"); err != nil {
		return err
	}
	if err := ensureIndex("notifications", "idx_user_actor",
		"ALTER TABLE notifications ADD KEY idx_user_actor (user_id, actor_id, id)"); err != nil {
		return err
	}

	if !added {
		return nil
	}
	_, err := db.Exec(
		`UPDATE notifications SET severity = CASE
		        WHEN type IN ('contract_defaulted', 'contract_strict_exit') THEN 'critical'
		        WHEN type IN ('contract_missing', 'contract_overdue') THEN 'warn'
		        ELSE 'info' END`,
	)
	return err
}

// widenNotificationBody 把 body 从 VARCHAR(512) 扩成 TEXT，规则改动的文案会带完整的前后对照。
func widenNotificationBody() error {
	var dataType string
	if err := db.QueryRow(
		`SELECT DATA_TYPE FROM information_schema.columns
		  WHERE table_schema = DATABASE() AND table_name = 'notifications' AND column_name = 'body'`,
	).Scan(&dataType); err != nil {
		return err
	}
	if dataType == "text" {
		return nil
	}
	_, err := db.Exec("ALTER TABLE notifications MODIFY body TEXT NOT NULL COMMENT '生成时的文案快照'")
	return err
}

// archiveOverlappingContracts 让历史数据符合「周期不重叠」：被更新合约覆盖的活跃合约改为归档。
func archiveOverlappingContracts() error {
	_, err := db.Exec(
		`UPDATE contracts c
		   JOIN contracts k ON k.user_id = c.user_id AND k.id > c.id AND k.status = 'active'
		    SET c.status = 'archived'
		  WHERE c.status = 'active'
		    AND c.start_date <= DATE_ADD(k.start_date, INTERVAL k.period_days - 1 DAY)
		    AND DATE_ADD(c.start_date, INTERVAL c.period_days - 1 DAY) >= k.start_date`,
	)
	return err
}

// backfillBudgets 给从未设置过每月可花的旧用户，按现有合约的月度占用回填。
func backfillBudgets() error {
	rows, err := db.Query("SELECT id FROM users WHERE monthly_budget = 0")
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
		if _, err := db.Exec("UPDATE users SET monthly_budget = ? WHERE id = ?", peak, id); err != nil {
			return err
		}
	}
	return nil
}

func columnExists(table, column string) (bool, error) {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM information_schema.columns
		  WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
		table, column,
	).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func dropColumnIfExists(table, column string) error {
	ok, err := columnExists(table, column)
	if err != nil || !ok {
		return err
	}
	_, err = db.Exec("ALTER TABLE `" + table + "` DROP COLUMN `" + column + "`")
	return err
}

func dropIndexIfExists(table, index string) error {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics
		  WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?`,
		table, index,
	).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	_, err := db.Exec("ALTER TABLE `" + table + "` DROP INDEX `" + index + "`")
	return err
}

func ensureColumn(table, column, ddl string) error {
	ok, err := columnExists(table, column)
	if err != nil || ok {
		return err
	}
	_, err = db.Exec(ddl)
	return err
}

func ensureIndex(table, index, ddl string) error {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics
		  WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?`,
		table, index,
	).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		_, err := db.Exec(ddl)
		return err
	}
	return nil
}
