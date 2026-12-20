package contract

import (
	"database/sql"
	"testing"
	"time"
)

func TestCheckinStatusAllowed(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	exitDay := day(2026, 12, 10)
	null := sql.NullTime{}
	exited := sql.NullTime{Time: exitDay, Valid: true}

	cases := []struct {
		name      string
		status    string
		abandoned sql.NullTime
		today     time.Time
		wantOK    bool
		wantMsg   string
	}{
		{"进行中", "active", null, day(2026, 12, 9), true, ""},
		{"已认输未退出", "failed", null, day(2026, 12, 20), true, ""},
		{"已认输退出当天", "failed", exited, exitDay, true, ""},
		{"已认输退出次日", "failed", exited, day(2026, 12, 11), false, "合约已提前退出，无法打卡"},
		{"和平退出当天", "abandoned", exited, exitDay, true, ""},
		{"和平退出次日", "abandoned", exited, day(2026, 12, 11), false, "合约已结束，无法打卡"},
		{"已结算", "settled", null, day(2026, 12, 9), false, "合约已结束，无法打卡"},
		{"已归档", "archived", null, day(2026, 12, 9), false, "合约已结束，无法打卡"},
	}
	for _, c := range cases {
		ok, msg := checkinStatusAllowed(c.status, c.abandoned, c.today)
		if ok != c.wantOK || msg != c.wantMsg {
			t.Errorf("%s: got (%v, %q) want (%v, %q)", c.name, ok, msg, c.wantOK, c.wantMsg)
		}
	}
}
