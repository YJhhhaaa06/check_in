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
	// 老用户没有总预算：用当前活跃合约的预算之和回填，避免升级后无法新建合约。
	if _, err := db.Exec(
		`UPDATE users u SET monthly_budget = (
		   SELECT COALESCE(SUM(c.monthly_budget), 0) FROM contracts c
		    WHERE c.user_id = u.id AND c.status = 'active'
		 ) WHERE u.monthly_budget = 0`,
	); err != nil {
		return err
	}
	return ensureIndex("users", "uk_account",
		"ALTER TABLE users ADD UNIQUE KEY uk_account (account)")
}

func ensureColumn(table, column, ddl string) error {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM information_schema.columns
		  WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`,
		table, column,
	).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		_, err := db.Exec(ddl)
		return err
	}
	return nil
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
