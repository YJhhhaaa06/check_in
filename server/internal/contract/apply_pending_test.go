package contract

import (
	"testing"

	"checkin/internal/quota"
)

func TestApplyPendingToCalendar(t *testing.T) {
	cells := []quota.DayCell{
		{Date: "2026-12-19", Earned: 0, Possible: 5000, Missed: true},
		{Date: "2026-12-20", Earned: 2000, Possible: 5000, Partial: true},
	}
	applyPendingToCalendar(cells, map[string]int64{"2026-12-19": 5000})
	if cells[0].Pending != 5000 || cells[0].Missed {
		t.Fatalf("有待确认的过去日应展示 pending 且不再标为断签，得到 %+v", cells[0])
	}
	if cells[1].Pending != 0 {
		t.Fatalf("没有待确认的日期不应变化，得到 %+v", cells[1])
	}
}
