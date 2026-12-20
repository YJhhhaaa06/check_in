package platform

import (
	"testing"
	"time"
)

func TestParseDBUTC(t *testing.T) {
	got, err := ParseDBUTC("2026-12-19 00:00:00")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	want := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("期望 %v，得到 %v", want, got)
	}
	if unix := DBUnixFromUTC("2026-12-19 00:00:00"); unix != want.Unix() {
		t.Fatalf("期望 Unix %d，得到 %d", want.Unix(), unix)
	}
}
