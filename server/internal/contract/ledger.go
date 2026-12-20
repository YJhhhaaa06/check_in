package contract

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"checkin/internal/auth"
	"checkin/internal/platform"
)

// 手记只记「每日支出总额」，存在服务端以便跨设备与认输快照；
// 它不是证据，不参与违约判定，也不对监督者展示。

type ledgerEntry struct {
	Date   string `json:"date"`
	Amount int64  `json:"amount"` // 分
}

type ledgerView struct {
	Entries []ledgerEntry `json:"entries"`
	Total   int64         `json:"total"`
}

// loadLedger 读取合约的手记，按日期倒序。
func loadLedger(contractID int64) ([]ledgerEntry, error) {
	rows, err := platform.DB.Query(
		`SELECT entry_date, amount FROM contract_ledger
		  WHERE contract_id = ? ORDER BY entry_date DESC`, contractID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ledgerEntry, 0)
	for rows.Next() {
		var day time.Time
		var amount int64
		if err := rows.Scan(&day, &amount); err != nil {
			return nil, err
		}
		out = append(out, ledgerEntry{Date: day.Format("2006-01-02"), Amount: amount})
	}
	return out, rows.Err()
}

// ledgerTotal 汇总合约的手记支出。
func ledgerTotal(contractID int64) (int64, error) {
	var total int64
	err := platform.DB.QueryRow(
		"SELECT COALESCE(SUM(amount), 0) FROM contract_ledger WHERE contract_id = ?", contractID,
	).Scan(&total)
	return total, err
}

// loadWritableLedgerContract 只允许所有者修改进行中合约的手记。
func loadWritableLedgerContract(w http.ResponseWriter, userID, contractID int64) (*contractRule, bool) {
	cur, err := loadContractRule(userID, contractID)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return nil, false
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return nil, false
	}
	if cur.Status != "active" {
		platform.WriteError(w, http.StatusConflict, "合约已结束，不能再修改手记")
		return nil, false
	}
	today := platform.TodayDate()
	if today.Before(cur.StartDate) {
		platform.WriteError(w, http.StatusConflict, "合约还没开始，不能记手记")
		return nil, false
	}
	if today.After(cur.end()) {
		platform.WriteError(w, http.StatusConflict, "合约周期已结束，不能再修改手记")
		return nil, false
	}
	return cur, true
}

// parseLedgerDate 手记允许补录，但不能早于合约起始日、不能晚于今天。
func parseLedgerDate(w http.ResponseWriter, raw string, start, end time.Time) (string, bool) {
	day, err := time.ParseInLocation("2006-01-02", raw, time.Local)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "日期格式应为 YYYY-MM-DD")
		return "", false
	}
	if day.Before(start) || day.After(end) || day.After(platform.TodayDate()) {
		platform.WriteError(w, http.StatusBadRequest, "只能记合约周期内、且不晚于今天的支出")
		return "", false
	}
	return day.Format("2006-01-02"), true
}

func writeLedger(w http.ResponseWriter, contractID int64) {
	entries, err := loadLedger(contractID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取手记失败")
		return
	}
	total := int64(0)
	for _, e := range entries {
		total += e.Amount
	}
	platform.WriteJSON(w, http.StatusOK, ledgerView{Entries: entries, Total: total})
}

// handleGetLedger 只有所有者能读手记；监督者不能看到任何明细。
func HandleGetLedger(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	if _, err := loadContractRule(auth.CurrentUser(r), id); err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "合约不存在")
		return
	} else if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取合约失败")
		return
	}
	writeLedger(w, id)
}

// handlePutLedgerEntry 按日期覆盖当天的手记总额；同一天多笔由前端自行相加。
func HandlePutLedgerEntry(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	cur, ok := loadWritableLedgerContract(w, me, id)
	if !ok {
		return
	}
	date, ok := parseLedgerDate(w, r.PathValue("date"), cur.StartDate, cur.end())
	if !ok {
		return
	}

	var req struct {
		Amount int64 `json:"amount"` // 分
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if req.Amount <= 0 {
		platform.WriteError(w, http.StatusBadRequest, "手记金额必须大于 0")
		return
	}

	if _, err := platform.DB.Exec(
		`INSERT INTO contract_ledger (contract_id, entry_date, amount)
		 VALUES (?, ?, ?)
		 ON DUPLICATE KEY UPDATE amount = VALUES(amount)`,
		id, date, req.Amount,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "保存手记失败")
		return
	}
	writeLedger(w, id)
}

func HandleDeleteLedgerEntry(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "合约 ID 无效")
		return
	}
	cur, ok := loadWritableLedgerContract(w, me, id)
	if !ok {
		return
	}
	date, ok := parseLedgerDate(w, r.PathValue("date"), cur.StartDate, cur.end())
	if !ok {
		return
	}
	if _, err := platform.DB.Exec(
		"DELETE FROM contract_ledger WHERE contract_id = ? AND entry_date = ?", id, date,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "删除手记失败")
		return
	}
	writeLedger(w, id)
}
