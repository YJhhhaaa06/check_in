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
	return nil
}
