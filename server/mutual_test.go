package main

import (
	"database/sql"
	"testing"
	"time"
)

func TestMutualWindowCovers(t *testing.T) {
	from := day(2026, 12, 20)
	to := day(2026, 12, 22)
	open := mutualWindow{From: from}
	closed := mutualWindow{From: from, To: to, ToValid: true}

	if open.covers(day(2026, 12, 19)) {
		t.Fatal("生效日前不应覆盖")
	}
	if !open.covers(from) || !open.covers(day(2026, 12, 25)) {
		t.Fatal("未结束的关系应从生效日起一直覆盖")
	}
	if closed.covers(day(2026, 12, 23)) {
		t.Fatal("结束日之后不应覆盖")
	}
	if !closed.covers(from) || !closed.covers(to) {
		t.Fatal("生效日与结束日当天都应覆盖")
	}
}

func TestApprovalWindowByDay(t *testing.T) {
	checkin := day(2026, 12, 19)
	if got := approvalLastDay(checkin); !got.Equal(day(2026, 12, 21)) {
		t.Fatalf("最后确认日 = %v，期望 2026-12-21", got)
	}
	if got := pendingCutoffDate(day(2026, 12, 21)); !got.Equal(checkin) {
		t.Fatalf("D+2 的 pending 截止日 = %v，期望 %v", got, checkin)
	}
	if got := pendingCutoffDate(day(2026, 12, 22)); !got.Equal(day(2026, 12, 20)) {
		t.Fatalf("D+3 的 pending 截止日 = %v，期望 2026-12-20", got)
	}

	cases := []struct {
		name  string
		today time.Time
		want  string
	}{
		{"打卡当天", day(2026, 12, 19), checkinPending},
		{"后一天", day(2026, 12, 20), checkinPending},
		{"后两天", day(2026, 12, 21), checkinPending},
		{"第三天零点", day(2026, 12, 22), checkinExpired},
	}
	for _, c := range cases {
		if got := effectiveCheckinStatus(checkinPending, checkin, c.today); got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	if got := effectiveCheckinStatus(checkinApproved, checkin, day(2026, 12, 30)); got != checkinApproved {
		t.Fatalf("approved 不应因日期变化改变，得到 %q", got)
	}
	if got := effectiveCheckinStatus(checkinRejected, checkin, day(2026, 12, 30)); got != checkinRejected {
		t.Fatalf("rejected 不应自动变成 approved，得到 %q", got)
	}
}

func TestCanResubmitCheckin(t *testing.T) {
	checkin := day(2026, 12, 19)
	if !canResubmitCheckin(checkinRejected, checkin, day(2026, 12, 19)) {
		t.Fatal("打卡当天被拒绝应允许重新提交")
	}
	if canResubmitCheckin(checkinRejected, checkin, day(2026, 12, 20)) {
		t.Fatal("打卡日已过不应允许重新提交")
	}
	if canResubmitCheckin(checkinPending, checkin, day(2026, 12, 19)) {
		t.Fatal("待确认不应走重新提交")
	}
}

func TestMutualEligibilityMessage(t *testing.T) {
	today := day(2026, 12, 19)
	base := mutualContractInfo{
		ID: 1, UserID: 1, Status: "active", Strict: true,
		StartDate: day(2026, 12, 1), PeriodDays: 30,
	}
	if msg := mutualEligibilityMessage(&base, today); msg != "" {
		t.Fatalf("满足条件的合约应通过，得到 %q", msg)
	}
	notStrict := base
	notStrict.Strict = false
	if msg := mutualEligibilityMessage(&notStrict, today); msg == "" {
		t.Fatal("非严格模式应被拒绝")
	}
	endsToday := base
	endsToday.StartDate = day(2026, 11, 20) // 30 天，12-19 最后一天
	if msg := mutualEligibilityMessage(&endsToday, today); msg == "" {
		t.Fatal("明天不在周期内应被拒绝")
	}
	ended := base
	ended.Status = "abandoned"
	if msg := mutualEligibilityMessage(&ended, today); msg == "" {
		t.Fatal("非 active 合约应被拒绝")
	}
}

func TestMutualActiveEnd(t *testing.T) {
	today := day(2026, 12, 19)
	active := mutualContractInfo{Status: "active", StartDate: day(2026, 12, 1), PeriodDays: 30}
	end, ended := active.mutualActiveEnd(today)
	if ended || !end.Equal(day(2026, 12, 30)) {
		t.Fatalf("进行中合约 = (%v,%v)，期望 (2026-12-30,false)", end, ended)
	}
	expired := mutualContractInfo{Status: "active", StartDate: day(2026, 11, 1), PeriodDays: 10}
	end, ended = expired.mutualActiveEnd(today)
	if !ended || !end.Equal(day(2026, 11, 10)) {
		t.Fatalf("周期已过 = (%v,%v)，期望 (2026-11-10,true)", end, ended)
	}
	abandoned := mutualContractInfo{
		Status: "abandoned", StartDate: day(2026, 12, 1), PeriodDays: 30,
		AbandonedOn: sql.NullTime{Time: day(2026, 12, 19), Valid: true},
	}
	end, ended = abandoned.mutualActiveEnd(today)
	if !ended || !end.Equal(today) {
		t.Fatalf("和平退出当天仍应覆盖，得到 (%v,%v)", end, ended)
	}
	failed := mutualContractInfo{
		Status: "failed", StartDate: day(2026, 12, 1), PeriodDays: 30,
		FailedOn: sql.NullTime{Time: day(2026, 12, 15), Valid: true},
	}
	end, ended = failed.mutualActiveEnd(today)
	if !ended || !end.Equal(day(2026, 12, 15)) {
		t.Fatalf("认输关系应截到认输日，得到 (%v,%v)", end, ended)
	}
}

func TestApplyPendingToCalendar(t *testing.T) {
	cells := []dayCell{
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
