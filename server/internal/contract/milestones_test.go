package contract

import (
	"testing"
	"time"
)

func TestSubmissionState(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	end := day(2026, 12, 10)
	cases := []struct {
		name   string
		status string
		due    time.Time
		today  time.Time
		want   string
	}{
		{"进行中", "active", end, day(2026, 12, 1), "active"},
		{"到期日", "active", end, end, "due"},
		{"D+2", "active", end, end.AddDate(0, 0, 2), "due"},
		{"D+3", "active", end, end.AddDate(0, 0, 3), "overdue"},
		{"D+6", "active", end, end.AddDate(0, 0, 6), "overdue"},
		{"D+7", "active", end, end.AddDate(0, 0, 7), "missing"},
		{"D+13", "active", end, end.AddDate(0, 0, 13), "missing"},
		{"D+14", "active", end, end.AddDate(0, 0, 14), "defaulted"},
		{"已延期", "active", end.AddDate(0, 0, 7), end.AddDate(0, 0, 3), "due"},
		{"已结算", "settled", end, end.AddDate(0, 0, 20), "settled"},
		{"已放弃", "abandoned", end, end, "abandoned"},
		{"已认输", "failed", end, end.AddDate(0, 0, 20), "failed"},
	}
	for _, c := range cases {
		if got := submissionState(c.status, end, c.due, c.today); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
