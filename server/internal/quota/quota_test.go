package quota

import (
	"testing"
	"time"
)

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

func TestGoalVersionCoverage(t *testing.T) {
	closed := GoalVersion{Quota: 1000, From: day(2026, 11, 29), To: day(2026, 11, 29)}
	if !closed.Covers(day(2026, 11, 29)) {
		t.Fatal("生效当天应该算完成日")
	}
	if closed.Covers(day(2026, 11, 30)) {
		t.Fatal("结束日之后不应该再生效")
	}

	open := GoalVersion{Quota: 1000, From: day(2026, 11, 29)}
	if !open.Covers(day(2026, 12, 28)) {
		t.Fatal("未关闭的版本应该一直生效")
	}
	if open.Covers(day(2026, 11, 28)) {
		t.Fatal("生效日之前不应该生效")
	}

	if got := open.overlapDays(day(2026, 11, 1), day(2026, 12, 5)); got != 7 {
		t.Fatalf("重叠天数 = %d，期望 7", got)
	}
	if got := closed.overlapDays(day(2026, 11, 1), day(2026, 12, 5)); got != 1 {
		t.Fatalf("已关闭版本重叠天数 = %d，期望 1", got)
	}
}

func TestComputeStatsPartialday(t *testing.T) {
	start := day(2026, 11, 29)
	end := day(2026, 12, 1)
	goals := []GoalVersion{
		{Key: "a", Quota: 3000, From: start},
		{Key: "b", Quota: 2000, From: start},
		{Key: "c", Quota: 1000, From: start},
	}
	checkins := map[string]DayCheckins{
		"2026-11-29": {"a": 3000, "b": 2000},
	}
	st := ComputeStats(start, end, 70000, goals, checkins, day(2026, 11, 30))

	if st.TotalQuota != 88000 {
		t.Fatalf("总额度 = %d，期望 88000", st.TotalQuota)
	}
	if st.Unlocked != 75000 {
		t.Fatalf("已解锁 = %d，期望 75000", st.Unlocked)
	}
	if st.Lost != 1000 {
		t.Fatalf("断签损失 = %d，期望 1000", st.Lost)
	}
	if st.CompletionRate != 83 {
		t.Fatalf("完成率 = %d，期望 83", st.CompletionRate)
	}
	if st.FinishedDays != 1 || st.Elapsed != 2 {
		t.Fatalf("天数 = %d/%d，期望 1/2", st.FinishedDays, st.Elapsed)
	}
	if st.DailyUnlock != 6000 || st.TodayEarned != 0 {
		t.Fatalf("今日 = %d/%d，期望 0/6000", st.TodayEarned, st.DailyUnlock)
	}
	if !st.Calendar[0].Partial {
		t.Fatal("只完成部分目标的那天应该标记为部分完成")
	}
	if !st.Calendar[1].IsToday {
		t.Fatal("今天应该被标记")
	}
	if st.GoalDone["a"] != 1 || st.GoalDone["c"] != 0 {
		t.Fatalf("目标完成天数 = %v", st.GoalDone)
	}
}

func TestComputeStatsNoFinishedday(t *testing.T) {
	start := day(2026, 11, 29)
	goals := []GoalVersion{{Key: "a", Quota: 1000, From: start}}
	st := ComputeStats(start, start, 0, goals, nil, start)
	if st.CompletionRate != 100 {
		t.Fatalf("没有完整的一天时完成率应为 100，得到 %d", st.CompletionRate)
	}
}

func TestUsageInMonthKeepsInitialInStartMonth(t *testing.T) {
	start := day(2026, 11, 15)
	end := start.AddDate(0, 0, 29) // 2026-12-14
	goals := []GoalVersion{{Key: "a", Quota: 6000, From: start}}

	nov := ContractUsageInMonth(70000, start, end, goals, day(2026, 11, 1), day(2026, 11, 30))
	if nov != 70000+16*6000 {
		t.Fatalf("11 月占用 = %d，期望 %d", nov, 70000+16*6000)
	}
	dec := ContractUsageInMonth(70000, start, end, goals, day(2026, 12, 1), day(2026, 12, 31))
	if dec != 14*6000 {
		t.Fatalf("12 月占用 = %d，期望 %d", dec, 14*6000)
	}
	if nov+dec != TotalQuota(70000, start, end, goals) {
		t.Fatalf("跨月占用之和应等于总额度")
	}
}

func TestFinalCeilingEqualsUnlockedAtEnd(t *testing.T) {
	start := day(2026, 11, 29)
	end := day(2026, 12, 3)
	goals := []GoalVersion{{Key: "a", Quota: 1000, From: start}}
	checkins := map[string]DayCheckins{
		"2026-11-29": {"a": 1000},
		// 11-30 断签
		"2026-12-01": {"a": 1000},
	}
	st := ComputeStats(start, end, 500, goals, checkins, end.AddDate(0, 0, 1))
	ceiling := st.TotalQuota - st.Lost
	if ceiling != st.Unlocked {
		t.Fatalf("期末上限 = %d，已解锁 = %d，期望相等", ceiling, st.Unlocked)
	}
	if ceiling != 2500 {
		t.Fatalf("期末上限 = %d，期望 2500", ceiling)
	}
}

func TestGoalVersionChangeKeepsHistory(t *testing.T) {
	start := day(2026, 11, 29)
	goals := []GoalVersion{
		{Key: "a", Quota: 1000, From: start, To: day(2026, 11, 29)},
		{Key: "a", Quota: 1500, From: day(2026, 11, 30)},
	}
	if got := TotalQuota(0, start, day(2026, 12, 1), goals); got != 1000+1500+1500 {
		t.Fatalf("改额度后的总额度 = %d，期望 4000", got)
	}
	now := GoalsOn(goals, day(2026, 11, 29))
	if len(now) != 1 || now[0].Quota != 1000 {
		t.Fatalf("历史日子应该用旧额度，得到 %+v", now)
	}
	now = GoalsOn(goals, day(2026, 12, 1))
	if len(now) != 1 || now[0].Quota != 1500 {
		t.Fatalf("新日子应该用新额度，得到 %+v", now)
	}
}
