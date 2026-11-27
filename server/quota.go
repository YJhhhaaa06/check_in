package main

import "math"

// Quota 是一个合约的额度结构。
type Quota struct {
	Initial float64 // I：初始额度，预支自总预算
	Daily   float64 // U：每日解锁
	Cap     float64 // 池子上限 = 月度预算 B
}

// newQuota 按 B 与 N 推导额度结构，保证 I + N*U == B。
func newQuota(budget float64, days int) Quota {
	initial := round2(budget / float64(days) * 7)
	daily := round2((budget - initial) / float64(days))
	return Quota{Initial: initial, Daily: daily, Cap: budget}
}

// Unlocked 返回完成 n 天打卡后的可用额度，受池子上限约束。
func (q Quota) Unlocked(checkinDays int) float64 {
	v := q.Initial + float64(checkinDays)*q.Daily
	if v > q.Cap {
		return q.Cap
	}
	return round2(v)
}

// Lost 返回因断签累计少解锁的额度。
func (q Quota) Lost(missedDays int) float64 {
	if missedDays <= 0 {
		return 0
	}
	return round2(float64(missedDays) * q.Daily)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
