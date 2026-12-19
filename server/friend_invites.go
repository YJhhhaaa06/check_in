package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

const friendInviteTTL = 7 * 24 * time.Hour

var friendInviteLimiter = newAttemptLimiter(20)

// handleCreateFriendInvite 生成或复用当前用户的一条有效邀请链接。
func handleCreateFriendInvite(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	if !friendInviteLimiter.allow(strconv.FormatInt(me, 10)) {
		writeError(w, http.StatusTooManyRequests, "操作过于频繁，请稍后再试")
		return
	}
	_, _ = db.Exec(
		"DELETE FROM friend_invites WHERE from_user_id = ? AND expires_at < UTC_TIMESTAMP()", me,
	)

	var token string
	var expires int64
	err := db.QueryRow(
		`SELECT token, CAST(UNIX_TIMESTAMP(expires_at) AS SIGNED)
		   FROM friend_invites
		  WHERE from_user_id = ? AND accepted_by IS NULL AND expires_at > UTC_TIMESTAMP()
		  ORDER BY id DESC LIMIT 1`, me,
	).Scan(&token, &expires)
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"token": token, "expiresAt": expires})
		return
	}
	if err != sql.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "生成邀请链接失败")
		return
	}

	token = newUUID()
	expiresAt := time.Now().UTC().Add(friendInviteTTL)
	// 用 UTC 字符串写入，避免驱动按 loc=Local 转换后与 UTC_TIMESTAMP() 差 8 小时。
	if _, err := db.Exec(
		"INSERT INTO friend_invites (from_user_id, token, expires_at) VALUES (?, ?, ?)",
		me, token, expiresAt.Format("2006-01-02 15:04:05"),
	); err != nil {
		writeError(w, http.StatusInternalServerError, "生成邀请链接失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token": token, "expiresAt": expiresAt.Unix(),
	})
}

// handleGetFriendInvite 公开读取邀请人信息，不需要登录。
func handleGetFriendInvite(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	var account, name string
	var expires int64
	err := db.QueryRow(
		`SELECT u.account, u.name, CAST(UNIX_TIMESTAMP(i.expires_at) AS SIGNED)
		   FROM friend_invites i JOIN users u ON u.id = i.from_user_id
		  WHERE i.token = ? AND i.accepted_by IS NULL AND i.expires_at > UTC_TIMESTAMP()`, token,
	).Scan(&account, &name, &expires)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "邀请链接无效或已过期")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取邀请链接失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"account": account, "name": name, "expiresAt": expires,
	})
}

// handleAcceptFriendInvite 接受一次性邀请，并清掉双方之间可能存在的待处理申请。
func handleAcceptFriendInvite(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	token := r.PathValue("token")

	var inviteID, fromID int64
	err := db.QueryRow(
		`SELECT id, from_user_id FROM friend_invites
		  WHERE token = ? AND accepted_by IS NULL AND expires_at > UTC_TIMESTAMP()`, token,
	).Scan(&inviteID, &fromID)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "邀请链接无效或已过期")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if fromID == me {
		writeError(w, http.StatusBadRequest, "不能接受自己的邀请")
		return
	}

	var n int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM friendships WHERE user_id = ? AND friend_id = ?", me, fromID,
	).Scan(&n); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "你们已经是好友")
		return
	}

	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		`UPDATE friend_invites SET accepted_by = ?, accepted_at = UTC_TIMESTAMP()
		  WHERE id = ? AND accepted_by IS NULL`, me, inviteID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		writeError(w, http.StatusConflict, "邀请已被使用")
		return
	}
	if _, err := tx.Exec(
		"INSERT IGNORE INTO friendships (user_id, friend_id) VALUES (?, ?), (?, ?)",
		me, fromID, fromID, me,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if _, err := tx.Exec(
		`UPDATE friend_requests SET status = 'accepted', responded_at = UTC_TIMESTAMP()
		  WHERE status = 'pending'
		    AND ((from_user_id = ? AND to_user_id = ?) OR (from_user_id = ? AND to_user_id = ?))`,
		me, fromID, fromID, me,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}

	actor := currentAuth(r).Account
	if actor == "" {
		actor = "对方"
	}
	createNotification(fromID, "friend_accepted", severityInfo, me, 0,
		fmt.Sprintf("%s 通过邀请链接加你为好友", actor))

	var u friendUser
	if err := db.QueryRow(
		`SELECT u.id, u.account, `+displayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.id = ?`, me, fromID,
	).Scan(&u.ID, &u.Account, &u.Name); err != nil {
		writeError(w, http.StatusInternalServerError, "接受邀请失败")
		return
	}
	writeJSON(w, http.StatusOK, u)
}
