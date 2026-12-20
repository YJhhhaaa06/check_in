package platform

import (
	"crypto/rand"
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"
)

type RowScanner interface {
	Scan(dest ...any) error
}

type RowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

const UTCTimeLayout = "2006-01-02 15:04:05"

func UTCNowString() string {
	return time.Now().UTC().Format(UTCTimeLayout)
}

func ParseDBUTC(raw string) (time.Time, error) {
	return time.ParseInLocation(UTCTimeLayout, raw, time.UTC)
}

func DBUnixFromUTC(raw string) int64 {
	t, err := ParseDBUTC(raw)
	if err != nil {
		log.Printf("解析 UTC 时间失败: %v", err)
		return 0
	}
	return t.Unix()
}

type AttemptLimiter struct {
	mu     sync.Mutex
	window time.Time
	counts map[string]int
	limit  int
}

func NewAttemptLimiter(limit int) *AttemptLimiter {
	return &AttemptLimiter{counts: make(map[string]int), limit: limit}
}

func (l *AttemptLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.window) > 5*time.Minute {
		l.window = now
		l.counts = make(map[string]int)
	}
	if l.counts[key] >= l.limit {
		return false
	}
	l.counts[key]++
	return true
}

func (l *AttemptLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.counts, key)
}

func NewUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
