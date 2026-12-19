package main

import (
	"encoding/json"
	"net/http"
	"strconv"
)

// handleSetFriendRemark 设置或覆盖当前用户对某位好友的备注。
func handleSetFriendRemark(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	friendID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}
	if friendID == me {
		writeError(w, http.StatusBadRequest, "不能给自己设置备注")
		return
	}

	var req struct {
		Remark string `json:"remark"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	remark, err := normalizeDisplayText(req.Remark, "备注")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE id = ?", friendID).Scan(&n); err != nil {
		writeError(w, http.StatusInternalServerError, "设置备注失败")
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	ok, err := areFriends(me, friendID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "设置备注失败")
		return
	}
	if !ok {
		writeError(w, http.StatusForbidden, "只能给好友设置备注")
		return
	}

	if _, err := db.Exec(
		`INSERT INTO friend_remarks (owner_id, target_id, remark, updated_at)
		 VALUES (?, ?, ?, UTC_TIMESTAMP())
		 ON DUPLICATE KEY UPDATE remark = ?, updated_at = UTC_TIMESTAMP()`,
		me, friendID, remark, remark,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "设置备注失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"remark": remark})
}

// handleClearFriendRemark 清除备注；不要求仍是好友，方便解除好友后清理旧备注。
func handleClearFriendRemark(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	friendID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}
	if _, err := db.Exec(
		"DELETE FROM friend_remarks WHERE owner_id = ? AND target_id = ?", me, friendID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "清除备注失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
