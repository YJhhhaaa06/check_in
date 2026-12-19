package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

type friendUser struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
	Remark  string `json:"remark,omitempty"`
}

type friendRequestView struct {
	ID        int64      `json:"id"`
	User      friendUser `json:"user"`
	CreatedAt string     `json:"createdAt"`
}

type friendRequestsView struct {
	Incoming []friendRequestView `json:"incoming"`
	Outgoing []friendRequestView `json:"outgoing"`
}

var friendRequestLimiter = newAttemptLimiter(20)

// handleSendFriendRequest 通过账号精确查找并发送好友申请。
func handleSendFriendRequest(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	var req struct {
		Account string `json:"account"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	account, err := normalizeAccount(req.Account)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !friendRequestLimiter.allow(strconv.FormatInt(me, 10)) {
		writeError(w, http.StatusTooManyRequests, "操作过于频繁，请稍后再试")
		return
	}

	var target friendUser
	err = db.QueryRow(
		`SELECT u.id, COALESCE(u.account, ''), `+displayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.account = ?`, me, account,
	).Scan(&target.ID, &target.Account, &target.Name)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "没有找到这个账号")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if target.ID == me {
		writeError(w, http.StatusBadRequest, "不能添加自己")
		return
	}

	var n int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM friendships WHERE user_id = ? AND friend_id = ?", me, target.ID,
	).Scan(&n); err != nil {
		writeError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "你们已经是好友")
		return
	}

	if err := db.QueryRow(
		"SELECT COUNT(*) FROM friend_requests WHERE from_user_id = ? AND to_user_id = ? AND status = 'pending'",
		me, target.ID,
	).Scan(&n); err != nil {
		writeError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "申请已发送，等待对方接受")
		return
	}

	if err := db.QueryRow(
		"SELECT COUNT(*) FROM friend_requests WHERE from_user_id = ? AND to_user_id = ? AND status = 'pending'",
		target.ID, me,
	).Scan(&n); err != nil {
		writeError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "对方已经向你发送了申请，请到待处理中接受")
		return
	}

	res, err := db.Exec(
		"INSERT INTO friend_requests (from_user_id, to_user_id) VALUES (?, ?)", me, target.ID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	createNotification(
		target.ID, "friend_request", severityInfo, me, 0,
		fmt.Sprintf("%s 请求加你为好友", currentAuth(r).Account),
	)
	writeJSON(w, http.StatusCreated, friendRequestView{
		ID:        id,
		User:      target,
		CreatedAt: time.Now().Format("2006-01-02"),
	})
}

func handleListFriendRequests(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	incoming, err := queryFriendRequests(
		`SELECT r.id, u.id, u.account, `+displayNameExpr+`, DATE_FORMAT(r.created_at, '%Y-%m-%d')
		   FROM friend_requests r
		   JOIN users u ON u.id = r.from_user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE r.to_user_id = ? AND r.status = 'pending'
		  ORDER BY r.id DESC`, me, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取好友申请失败")
		return
	}
	outgoing, err := queryFriendRequests(
		`SELECT r.id, u.id, u.account, `+displayNameExpr+`, DATE_FORMAT(r.created_at, '%Y-%m-%d')
		   FROM friend_requests r
		   JOIN users u ON u.id = r.to_user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE r.from_user_id = ? AND r.status = 'pending'
		  ORDER BY r.id DESC`, me, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取好友申请失败")
		return
	}
	writeJSON(w, http.StatusOK, friendRequestsView{Incoming: incoming, Outgoing: outgoing})
}

func queryFriendRequests(query string, viewerID, userID int64) ([]friendRequestView, error) {
	rows, err := db.Query(query, viewerID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]friendRequestView, 0)
	for rows.Next() {
		var v friendRequestView
		if err := rows.Scan(&v.ID, &v.User.ID, &v.User.Account, &v.User.Name, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func handleAcceptFriendRequest(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "申请 ID 无效")
		return
	}

	var fromID int64
	err = db.QueryRow(
		"SELECT from_user_id FROM friend_requests WHERE id = ? AND to_user_id = ? AND status = 'pending'",
		id, me,
	).Scan(&fromID)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "申请不存在或已处理")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}

	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		"UPDATE friend_requests SET status = 'accepted', responded_at = CURRENT_TIMESTAMP WHERE id = ?", id,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	if _, err := tx.Exec(
		"INSERT IGNORE INTO friendships (user_id, friend_id) VALUES (?, ?), (?, ?)",
		me, fromID, fromID, me,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}

	createNotification(
		fromID, "friend_accepted", severityInfo, me, 0,
		fmt.Sprintf("%s 接受了你的好友申请", currentAuth(r).Account),
	)

	var u friendUser
	if err := db.QueryRow(
		`SELECT u.id, u.account, `+displayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.id = ?`, me, fromID,
	).Scan(&u.ID, &u.Account, &u.Name); err != nil {
		writeError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func handleDeclineFriendRequest(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "申请 ID 无效")
		return
	}
	res, err := db.Exec(
		"UPDATE friend_requests SET status = 'declined', responded_at = CURRENT_TIMESTAMP "+
			"WHERE id = ? AND to_user_id = ? AND status = 'pending'", id, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "拒绝申请失败")
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		writeError(w, http.StatusNotFound, "申请不存在或已处理")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleListFriends(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	rows, err := db.Query(
		`SELECT u.id, u.account, `+displayNameExpr+`, COALESCE(fr.remark, '')
		   FROM friendships f
		   JOIN users u ON u.id = f.friend_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE f.user_id = ?
		  ORDER BY u.account`, me, me,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取好友失败")
		return
	}
	defer rows.Close()

	out := make([]friendUser, 0)
	for rows.Next() {
		var u friendUser
		if err := rows.Scan(&u.ID, &u.Account, &u.Name, &u.Remark); err != nil {
			writeError(w, http.StatusInternalServerError, "读取好友失败")
			return
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "读取好友失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRemoveFriend 解除双向好友关系，并撤销双方之间的合约分享。
func handleRemoveFriend(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	friendID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}

	tx, err := db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		"DELETE FROM friendships WHERE (user_id = ? AND friend_id = ?) OR (user_id = ? AND friend_id = ?)",
		me, friendID, friendID, me,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	if _, err := tx.Exec(
		`DELETE cs FROM contract_shares cs JOIN contracts c ON c.id = cs.contract_id
		  WHERE (c.user_id = ? AND cs.user_id = ?) OR (c.user_id = ? AND cs.user_id = ?)`,
		me, friendID, friendID, me,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
