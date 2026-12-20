package social

import (
	"encoding/json"
	"net/http"
	"strconv"

	"checkin/internal/auth"
	"checkin/internal/platform"
	"checkin/internal/profile"
)

// handleSetFriendRemark 设置或覆盖当前用户对某位好友的备注。
func HandleSetFriendRemark(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	friendID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}
	if friendID == me {
		platform.WriteError(w, http.StatusBadRequest, "不能给自己设置备注")
		return
	}

	var req struct {
		Remark string `json:"remark"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	remark, err := profile.NormalizeDisplayText(req.Remark, "备注")
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	var n int
	if err := platform.DB.QueryRow("SELECT COUNT(*) FROM users WHERE id = ?", friendID).Scan(&n); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "设置备注失败")
		return
	}
	if n == 0 {
		platform.WriteError(w, http.StatusNotFound, "用户不存在")
		return
	}
	ok, err := AreFriends(me, friendID)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "设置备注失败")
		return
	}
	if !ok {
		platform.WriteError(w, http.StatusForbidden, "只能给好友设置备注")
		return
	}

	if _, err := platform.DB.Exec(
		`INSERT INTO friend_remarks (owner_id, target_id, remark, updated_at)
		 VALUES (?, ?, ?, UTC_TIMESTAMP())
		 ON DUPLICATE KEY UPDATE remark = ?, updated_at = UTC_TIMESTAMP()`,
		me, friendID, remark, remark,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "设置备注失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]string{"remark": remark})
}

// handleClearFriendRemark 清除备注；不要求仍是好友，方便解除好友后清理旧备注。
func HandleClearFriendRemark(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	friendID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}
	if _, err := platform.DB.Exec(
		"DELETE FROM friend_remarks WHERE owner_id = ? AND target_id = ?", me, friendID,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "清除备注失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
