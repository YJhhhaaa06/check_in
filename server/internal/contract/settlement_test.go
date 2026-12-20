package contract

import (
	"testing"
	"time"
)

func TestShouldPreviewSettlement(t *testing.T) {
	end := day(2026, 12, 10)
	cases := []struct {
		name   string
		status string
		today  time.Time
		want   bool
	}{
		{"进行中-结束前", "active", day(2026, 12, 9), true},
		{"进行中-结束日当天", "active", end, true},
		{"进行中-结束次日", "active", day(2026, 12, 11), false},
		{"和平退出", "abandoned", day(2026, 12, 9), false},
		{"已结算", "settled", day(2026, 12, 9), false},
		{"已认输", "failed", day(2026, 12, 9), false},
		{"已归档", "archived", day(2026, 12, 9), false},
	}
	for _, c := range cases {
		if got := shouldPreviewSettlement(c.status, c.today, end); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestCanConcede(t *testing.T) {
	if canConcede(0, 100) {
		t.Fatal("没有手记时不能认输")
	}
	if canConcede(100, 100) {
		t.Fatal("刚好等于最终上限时不能认输")
	}
	if !canConcede(101, 100) {
		t.Fatal("超过最终上限时应该允许认输")
	}
}
