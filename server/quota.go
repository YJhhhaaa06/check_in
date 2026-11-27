package main

// 所有金额单位是「分」，只用整数存储与计算。

// Quota 是一个合约的额度结构。
type Quota struct {
	Initial int64 // I：初始额度，预支自总预算
	Daily   int64 // U：每日解锁
	Cap     int64 // 池子上限 = 月度预算 B
}

// newQuota 按 B 与 N 推导额度结构。整除产生的零头用四舍五入吸收，
// 最终金额仍会被 Cap 截断，不会超过预算。
func newQuota(budget int64, days int) Quota {
	n := int64(days)
	initial := budget / n * 7
	daily := (budget - initial + n/2) / n
	return Quota{Initial: initial, Daily: daily, Cap: budget}
}

// Unlocked 返回完成 n 天打卡后的可用额度，受池子上限约束。
func (q Quota) Unlocked(checkinDays int) int64 {
	v := q.Initial + int64(checkinDays)*q.Daily
	if v > q.Cap {
		return q.Cap
	}
	return v
}

// Lost 返回因断签累计少解锁的额度。
func (q Quota) Lost(missedDays int) int64 {
	if missedDays <= 0 {
		return 0
	}
	return int64(missedDays) * q.Daily
}
