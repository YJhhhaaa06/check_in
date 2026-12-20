package quota

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"math"
	"time"

	"checkin/internal/platform"
)

// 所有金额单位是「分」，只用整数存储与计算。

// 打卡审批状态。
const (
	CheckinApproved = "approved"
	CheckinPending  = "pending"
	CheckinRejected = "rejected"
	CheckinExpired  = "expired"
)

// goalVersion 是目标的一个生效区间。改每日额度会关掉旧版本、开新版本，
// 历史日子的「应解锁」因此可以精确重建，不会被追溯修改。
type GoalVersion struct {
	ID    int64
	Key   string
	Name  string
	Quota int64
	From  time.Time
	To    time.Time // 零值表示仍然有效
}

func (g GoalVersion) Covers(d time.Time) bool {
	if d.Before(g.From) {
		return false
	}
	return g.To.IsZero() || !d.After(g.To)
}

// overlapDays 返回 [from, to] 与生效区间的重叠天数，含首尾。
func (g GoalVersion) overlapDays(from, to time.Time) int {
	start, end := from, to
	if g.From.After(start) {
		start = g.From
	}
	if !g.To.IsZero() && g.To.Before(end) {
		end = g.To
	}
	if end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Hours()/24) + 1
}

// dayCheckins 是某天已打卡的目标：goal_key → 打卡当时的额度快照。
type DayCheckins map[string]int64

// dayCell 表示日历里的一天。部分完成用 Earned / Possible 表达。
type DayCell struct {
	Date     string `json:"date"`
	Earned   int64  `json:"earned"`
	Pending  int64  `json:"pending,omitempty"`
	Possible int64  `json:"possible"`
	IsToday  bool   `json:"isToday"`
	IsFuture bool   `json:"isFuture"`
	Done     bool   `json:"done"`
	Partial  bool   `json:"partial"`
	Missed   bool   `json:"missed"`
}

type ContractStats struct {
	TotalQuota     int64
	DailyUnlock    int64
	Unlocked       int64
	Lost           int64
	EarnedSum      int64
	PossibleSum    int64
	CompletionRate int
	FinishedDays   int
	Elapsed        int
	FullDays       int
	TodayEarned    int64
	TodayPossible  int64
	Calendar       []DayCell
	GoalDone       map[string]int
	GoalPast       map[string]int
}

// computeStats 把合约的额度按天展开。所有数字都是纯函数的结果，随时可以重算。
func ComputeStats(start, end time.Time, initial int64, goals []GoalVersion, checkins map[string]DayCheckins, today time.Time) ContractStats {
	st := ContractStats{
		Calendar: make([]DayCell, 0, 32),
		GoalDone: make(map[string]int),
		GoalPast: make(map[string]int),
	}
	days := int(end.Sub(start).Hours()/24) + 1
	for i := 0; i < days; i++ {
		d := start.AddDate(0, 0, i)
		ds := d.Format("2006-01-02")
		possible := int64(0)
		for _, g := range goals {
			if g.Covers(d) {
				possible += g.Quota
			}
		}
		var earned int64
		for _, q := range checkins[ds] {
			earned += q
		}

		future := d.After(today)
		isToday := d.Equal(today)
		finished := !future && !isToday

		cell := DayCell{
			Date: ds, Earned: earned, Possible: possible,
			IsToday: isToday, IsFuture: future,
		}
		switch {
		case possible > 0 && earned >= possible:
			cell.Done = true
			st.FullDays++
		case earned > 0:
			cell.Partial = true
		case finished && possible > 0:
			cell.Missed = true
		}

		st.TotalQuota += possible
		st.Unlocked += earned
		if !future {
			st.Elapsed++
		}
		if finished {
			st.FinishedDays++
			st.PossibleSum += possible
			st.EarnedSum += earned
			if possible > earned {
				st.Lost += possible - earned
			}
			for _, g := range goals {
				if !g.Covers(d) {
					continue
				}
				st.GoalPast[g.Key]++
				if checkins[ds][g.Key] > 0 {
					st.GoalDone[g.Key]++
				}
			}
		}
		if isToday {
			st.TodayEarned = earned
			st.TodayPossible = possible
			for _, g := range goals {
				if g.Covers(d) {
					st.DailyUnlock += g.Quota
				}
			}
		}
		st.Calendar = append(st.Calendar, cell)
	}

	st.TotalQuota += initial
	st.Unlocked += initial
	if st.PossibleSum > 0 {
		st.CompletionRate = int(math.Round(float64(st.EarnedSum) / float64(st.PossibleSum) * 100))
	} else {
		// 还没有完整的一天，谈不上完成率，按满分处理，避免第一天就对账被判违约。
		st.CompletionRate = 100
	}
	return st
}

// goalsOn 返回某天生效的目标。同一 goal_key 的版本不会重叠，所以一天只会命中一条。
func GoalsOn(goals []GoalVersion, d time.Time) []GoalVersion {
	out := make([]GoalVersion, 0, len(goals))
	seen := make(map[string]bool, len(goals))
	for _, g := range goals {
		if !g.Covers(d) || seen[g.Key] {
			continue
		}
		seen[g.Key] = true
		out = append(out, g)
	}
	return out
}

// goalKeysOn 返回某天生效的目标标识，用于数量校验。
func GoalKeysOn(goals []GoalVersion, d time.Time) []string {
	now := GoalsOn(goals, d)
	out := make([]string, 0, len(now))
	for _, g := range now {
		out = append(out, g.Key)
	}
	return out
}

// distinctGoalKeys 统计目标数量，包含尚未生效与已经结束的版本。
func DistinctGoalKeys(goals []GoalVersion) int {
	seen := make(map[string]bool, len(goals))
	for _, g := range goals {
		seen[g.Key] = true
	}
	return len(seen)
}

// quotaSum 是目标额度在 [from, to] 内发出的总额，不含初始额度。
func quotaSum(from, to time.Time, goals []GoalVersion) int64 {
	if to.Before(from) {
		return 0
	}
	total := int64(0)
	for _, g := range goals {
		total += g.Quota * int64(g.overlapDays(from, to))
	}
	return total
}

// totalQuota 是合约的总额度 B = I + 每个目标在全周期发出的额度。
func TotalQuota(initial int64, start, end time.Time, goals []GoalVersion) int64 {
	return initial + quotaSum(start, end, goals)
}

// usageInMonth 是合约在某个自然月发出的额度：初始额度只记入起始日所在月。
func usageInMonth(initial int64, start time.Time, goals []GoalVersion, from, to time.Time) int64 {
	if to.Before(from) {
		return 0
	}
	total := quotaSum(from, to, goals)
	if !start.Before(from) && !start.After(to) {
		total += initial
	}
	return total
}

// contractUsageInMonth 把区间先与合约周期求交，再算该月的发出额度。
func ContractUsageInMonth(initial int64, start, end time.Time, goals []GoalVersion, from, to time.Time) int64 {
	if start.After(from) {
		from = start
	}
	if end.Before(to) {
		to = end
	}
	if to.Before(from) {
		return 0
	}
	return usageInMonth(initial, start, goals, from, to)
}

func LoadGoals(contractID int64) ([]GoalVersion, error) {
	rows, err := platform.DB.Query(
		`SELECT id, goal_key, name, daily_quota, effective_from, effective_to
		   FROM contract_goals WHERE contract_id = ? ORDER BY id`, contractID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]GoalVersion, 0, 4)
	for rows.Next() {
		var g GoalVersion
		var to sql.NullTime
		if err := rows.Scan(&g.ID, &g.Key, &g.Name, &g.Quota, &g.From, &to); err != nil {
			return nil, err
		}
		if to.Valid {
			g.To = to.Time
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// loadCheckins 只返回已生效（approved）的打卡，供额度统计使用；
// pending / rejected / expired 不计入已解锁与完成率。
func LoadCheckins(contractID int64) (map[string]DayCheckins, error) {
	out := make(map[string]DayCheckins)
	rows, err := platform.DB.Query(
		"SELECT goal_key, checkin_date, quota FROM checkins WHERE contract_id = ? AND status = ?",
		contractID, CheckinApproved,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var key string
		var d time.Time
		var q int64
		if err := rows.Scan(&key, &d, &q); err != nil {
			return nil, err
		}
		ds := d.Format("2006-01-02")
		if out[ds] == nil {
			out[ds] = DayCheckins{}
		}
		out[ds][key] = q
	}
	return out, rows.Err()
}

// newGoalKey 生成同一目标所有版本共享的标识。
func NewGoalKey() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return time.Now().Format("150405.000000")[:12]
	}
	return hex.EncodeToString(b)
}

func MonthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
}

func MonthEndOf(t time.Time) time.Time {
	return MonthStart(t).AddDate(0, 1, -1)
}

func MonthLabel(t time.Time) string {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location()).Format("2006 年 1 月")
}
