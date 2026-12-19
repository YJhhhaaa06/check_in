package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strconv"
)

// canConcede 只有在手记已经无法追回时才允许认输。
func canConcede(total, finalCeiling int64) bool {
	return total > 0 && total > finalCeiling
}

// handleConcede 主动认输：手记显示之后全勤也追不回时，用户自愿提前兑现结果。
// 认输不是系统判决，也不要求上传账单；它把当时的财务口径冻结成快照，
// 之后继续打卡只记习惯，不再解锁额度，也不再对账。
func handleConcede(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}

	cur, err := loadContractRule(me, id)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "合约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	if cur.Status != "active" {
		writeError(w, http.StatusConflict, "合约已结束，不能主动认输")
		return
	}
	today := todayDate()
	if today.Before(cur.StartDate) {
		writeError(w, http.StatusConflict, "合约还没开始，不能主动认输")
		return
	}
	if today.After(cur.end()) {
		writeError(w, http.StatusConflict, "合约周期已结束，请提交对账")
		return
	}

	view, err := loadContractView(me, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	total, err := ledgerTotal(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取手记失败")
		return
	}
	if total <= 0 {
		writeError(w, http.StatusBadRequest, "先记一笔支出，再决定要不要认输")
		return
	}
	// 只有在「之后全勤也追不回」时才允许认输；透支但还能补回时只做警告。
	if !canConcede(total, view.FinalCeiling) {
		writeError(w, http.StatusBadRequest, "手记支出还没有超过最终可解锁上限，之后全勤还能追回，先不用认输")
		return
	}

	res, err := db.Exec(
		`UPDATE contracts
		    SET status = 'failed', failed_on = ?, failed_spent = ?,
		        failed_unlocked = ?, failed_total_quota = ?, failed_ceiling = ?
		  WHERE id = ? AND user_id = ? AND status = 'active'`,
		today.Format("2006-01-02"), total, view.Unlocked, view.TotalQuota, view.FinalCeiling, id, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "认输失败")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		writeError(w, http.StatusConflict, "合约状态已变化，请刷新后重试")
		return
	}

	detail := fmt.Sprintf(
		"主动认输（按手记，不是对账结果）：手记支出 ¥%s，已解锁 ¥%s，最终可解锁上限 ¥%s",
		moneyText(total), moneyText(view.Unlocked), moneyText(view.FinalCeiling),
	)
	insertContractEvent(id, "failed", "failed", detail)
	if err := expirePendingCheckinsForContract(id); err != nil {
		log.Printf("关闭待确认打卡失败: %v", err)
	}
	if err := endMutualPairsForContract(id, today, mutualReasonFailed); err != nil {
		log.Printf("结束互相监督关系失败: %v", err)
	}

	pledgeVersion := latestPledgeImageVersion(id)
	body := fmt.Sprintf(
		"%s 主动认输了合约「%s」：按手记支出 ¥%s，已超过最终可解锁上限 ¥%s（总额度 ¥%s，断签损失 ¥%s），"+
			"即使之后每天全勤也追不回。这是按手记主动认输，不是账单对账结果。合约仍会继续打卡到 %s，但不再解锁额度。",
		actorText(currentAuth(r).Account), cur.Title, moneyText(total),
		moneyText(view.FinalCeiling), moneyText(view.TotalQuota), moneyText(view.Lost),
		cur.end().Format("2006-01-02"),
	)
	if pledgeVersion > 0 {
		body += "附上合约所有者预先上传的承诺资料。"
	}
	notifyContractSupervisors(id, me, "contract_failed", severityCritical, body, pledgeVersion)

	writeContractView(w, me, id)
}
