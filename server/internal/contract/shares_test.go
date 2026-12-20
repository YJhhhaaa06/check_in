package contract

import (
	"database/sql"
	"testing"

	"checkin/internal/quota"
)

func TestBuildDayGoalViews(t *testing.T) {
	today := day(2026, 12, 20)
	goals := []quota.GoalVersion{
		{ID: 1, Key: "g1", Name: "背单词", Quota: 1000, From: day(2026, 12, 18), To: day(2026, 12, 20)},
		{ID: 2, Key: "g2", Name: "跑步", Quota: 2000, From: day(2026, 12, 18), To: day(2026, 12, 20)},
		{ID: 3, Key: "g1", Name: "背单词", Quota: 1500, From: day(2026, 12, 21)},
		{ID: 4, Key: "g3", Name: "早起", Quota: 500, From: day(2026, 12, 21)},
	}
	records := map[string]map[string]checkinRecord{
		"2026-12-18": {
			"g1": {ID: 11, GoalKey: "g1", CheckinDate: day(2026, 12, 18), Quota: 1000, Status: quota.CheckinApproved},
		},
		"2026-12-19": {
			"g1": {ID: 12, GoalKey: "g1", CheckinDate: day(2026, 12, 19), Quota: 1000, Status: quota.CheckinPending,
				ApproverID: sql.NullInt64{Int64: 7, Valid: true}, ResubmitCount: 1},
		},
		"2026-12-20": {
			"g1": {ID: 13, GoalKey: "g1", CheckinDate: day(2026, 12, 20), Quota: 1000, Status: quota.CheckinPending,
				ApproverID: sql.NullInt64{Int64: 7, Valid: true}},
			"g2": {ID: 14, GoalKey: "g2", CheckinDate: day(2026, 12, 20), Quota: 2000, Status: quota.CheckinRejected,
				ApproverID: sql.NullInt64{Int64: 7, Valid: true}},
		},
	}
	dates := []string{"2026-12-17", "2026-12-18", "2026-12-19", "2026-12-20", "2026-12-21", "2026-12-22"}

	// 审批人视角：只有自己名下且未过 D+2 的 pending 才能处理。
	got := buildDayGoalViews(dates, goals, records, 7, today)
	if len(got) != len(dates) {
		t.Fatalf("天数 = %d，期望 %d", len(got), len(dates))
	}
	byDate := make(map[string]map[string]dayGoalView)
	for _, d := range got {
		m := make(map[string]dayGoalView)
		for _, g := range d.Goals {
			m[g.Key] = g
		}
		byDate[d.Date] = m
	}

	if _, ok := byDate["2026-12-17"]["g1"]; ok {
		t.Fatal("目标生效日之前不应出现在当天列表")
	}
	if g := byDate["2026-12-18"]["g1"]; g.Status != quota.CheckinApproved || g.CanDecide || g.CheckinID != 0 {
		t.Fatalf("已通过目标不应可审批：%+v", g)
	}
	if g := byDate["2026-12-19"]["g1"]; g.Status != quota.CheckinPending || !g.CanDecide || g.CheckinID != 12 || g.ResubmitCount != 1 {
		t.Fatalf("D-1 待确认应由审批人处理：%+v", g)
	}
	if g := byDate["2026-12-19"]["g2"]; g.Status != "missed" {
		t.Fatalf("D-1 未提交状态 = %q，期望 missed", g.Status)
	}
	if g := byDate["2026-12-20"]["g2"]; g.Status != quota.CheckinRejected || g.CanDecide || g.CheckinID != 0 {
		t.Fatalf("已驳回目标不应可审批：%+v", g)
	}
	// 12-21：g1 新版本额度 1500，g2 已结束不再出现，g3 明天生效。
	if g := byDate["2026-12-21"]["g1"]; g.Status != "future" || g.Quota != 1500 {
		t.Fatalf("未来日期应按新版本展示：%+v", g)
	}
	if _, ok := byDate["2026-12-21"]["g2"]; ok {
		t.Fatal("已结束的目标不应出现在 12-21")
	}
	if g := byDate["2026-12-21"]["g3"]; g.Status != "future" || g.Quota != 500 {
		t.Fatalf("明天起生效的目标应在 12-21 出现：%+v", g)
	}
	if g := byDate["2026-12-22"]["g3"]; g.Status != "future" {
		t.Fatalf("今天视图之外仍按日期状态：%+v", g)
	}

	// 非审批人（匿名或普通监督者）看到 pending 但没有审批入口。
	anon := buildDayGoalViews([]string{"2026-12-20"}, goals, records, 0, today)
	for _, g := range anon[0].Goals {
		if g.CanDecide || g.CheckinID != 0 {
			t.Fatalf("匿名视角不应可审批：%+v", g)
		}
		if g.Key == "g1" && g.Status != quota.CheckinPending {
			t.Fatalf("匿名视角应可见待确认状态：%+v", g)
		}
	}

	// 超过 D+2 的 pending 视为 expired 且不可再处理。
	expired := buildDayGoalViews([]string{"2026-12-19"}, goals, records, 7, day(2026, 12, 22))
	if g := expired[0].Goals[0]; g.Status != quota.CheckinExpired || g.CanDecide || g.CheckinID != 0 {
		t.Fatalf("超过确认期应失效且不可审批：%+v", g)
	}
	if g := buildDayGoalViews([]string{"2026-12-20"}, goals, records, 7, day(2026, 12, 20))[0].Goals[1]; g.Status != quota.CheckinRejected {
		t.Fatalf("被驳回状态应保留：%+v", g)
	}
}

func TestBuildDayGoalViewsTodayTodo(t *testing.T) {
	today := day(2026, 12, 20)
	goals := []quota.GoalVersion{{ID: 1, Key: "g1", Name: "背单词", Quota: 1000, From: day(2026, 12, 18)}}
	got := buildDayGoalViews([]string{"2026-12-20"}, goals, nil, 7, today)
	if len(got) != 1 || len(got[0].Goals) != 1 {
		t.Fatalf("应返回 1 天 1 个目标：%+v", got)
	}
	g := got[0].Goals[0]
	if g.Status != "todo" || g.CanDecide || g.Quota != 1000 {
		t.Fatalf("今天未打卡应为 todo：%+v", g)
	}
}
