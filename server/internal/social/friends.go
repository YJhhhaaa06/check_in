package social

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"checkin/internal/auth"
	"checkin/internal/mutual"
	"checkin/internal/notify"
	"checkin/internal/platform"
	"checkin/internal/profile"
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

var friendRequestLimiter = platform.NewAttemptLimiter(20)

// handleSendFriendRequest 通过账号精确查找并发送好友申请。
func HandleSendFriendRequest(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	var req struct {
		Account string `json:"account"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	account, err := auth.NormalizeAccount(req.Account)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !friendRequestLimiter.Allow(strconv.FormatInt(me, 10)) {
		platform.WriteError(w, http.StatusTooManyRequests, "操作过于频繁，请稍后再试")
		return
	}

	var target friendUser
	err = platform.DB.QueryRow(
		`SELECT u.id, COALESCE(u.account, ''), `+profile.DisplayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.account = ?`, me, account,
	).Scan(&target.ID, &target.Account, &target.Name)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "没有找到这个账号")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if target.ID == me {
		platform.WriteError(w, http.StatusBadRequest, "不能添加自己")
		return
	}

	var n int
	if err := platform.DB.QueryRow(
		"SELECT COUNT(*) FROM friendships WHERE user_id = ? AND friend_id = ?", me, target.ID,
	).Scan(&n); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if n > 0 {
		platform.WriteError(w, http.StatusConflict, "你们已经是好友")
		return
	}

	if err := platform.DB.QueryRow(
		"SELECT COUNT(*) FROM friend_requests WHERE from_user_id = ? AND to_user_id = ? AND status = 'pending'",
		me, target.ID,
	).Scan(&n); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if n > 0 {
		platform.WriteError(w, http.StatusConflict, "申请已发送，等待对方接受")
		return
	}

	if err := platform.DB.QueryRow(
		"SELECT COUNT(*) FROM friend_requests WHERE from_user_id = ? AND to_user_id = ? AND status = 'pending'",
		target.ID, me,
	).Scan(&n); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	if n > 0 {
		platform.WriteError(w, http.StatusConflict, "对方已经向你发送了申请，请到待处理中接受")
		return
	}

	res, err := platform.DB.Exec(
		"INSERT INTO friend_requests (from_user_id, to_user_id) VALUES (?, ?)", me, target.ID,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送申请失败")
		return
	}
	notify.CreateNotification(
		target.ID, "friend_request", notify.SeverityInfo, me, 0,
		fmt.Sprintf("%s 请求加你为好友", auth.CurrentAuth(r).Account),
	)
	platform.WriteJSON(w, http.StatusCreated, friendRequestView{
		ID:        id,
		User:      target,
		CreatedAt: time.Now().Format("2006-01-02"),
	})
}

func HandleListFriendRequests(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	incoming, err := queryFriendRequests(
		`SELECT r.id, u.id, u.account, `+profile.DisplayNameExpr+`, DATE_FORMAT(r.created_at, '%Y-%m-%d')
		   FROM friend_requests r
		   JOIN users u ON u.id = r.from_user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE r.to_user_id = ? AND r.status = 'pending'
		  ORDER BY r.id DESC`, me, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取好友申请失败")
		return
	}
	outgoing, err := queryFriendRequests(
		`SELECT r.id, u.id, u.account, `+profile.DisplayNameExpr+`, DATE_FORMAT(r.created_at, '%Y-%m-%d')
		   FROM friend_requests r
		   JOIN users u ON u.id = r.to_user_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE r.from_user_id = ? AND r.status = 'pending'
		  ORDER BY r.id DESC`, me, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取好友申请失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, friendRequestsView{Incoming: incoming, Outgoing: outgoing})
}

func queryFriendRequests(query string, viewerID, userID int64) ([]friendRequestView, error) {
	rows, err := platform.DB.Query(query, viewerID, userID)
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

func HandleAcceptFriendRequest(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "申请 ID 无效")
		return
	}

	var fromID int64
	err = platform.DB.QueryRow(
		"SELECT from_user_id FROM friend_requests WHERE id = ? AND to_user_id = ? AND status = 'pending'",
		id, me,
	).Scan(&fromID)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "申请不存在或已处理")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}

	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		"UPDATE friend_requests SET status = 'accepted', responded_at = CURRENT_TIMESTAMP WHERE id = ?", id,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	if _, err := tx.Exec(
		"INSERT IGNORE INTO friendships (user_id, friend_id) VALUES (?, ?), (?, ?)",
		me, fromID, fromID, me,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}

	notify.CreateNotification(
		fromID, "friend_accepted", notify.SeverityInfo, me, 0,
		fmt.Sprintf("%s 接受了你的好友申请", auth.CurrentAuth(r).Account),
	)

	var u friendUser
	if err := platform.DB.QueryRow(
		`SELECT u.id, u.account, `+profile.DisplayNameExpr+`
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.id = ?`, me, fromID,
	).Scan(&u.ID, &u.Account, &u.Name); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "接受申请失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, u)
}

func HandleDeclineFriendRequest(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "申请 ID 无效")
		return
	}
	res, err := platform.DB.Exec(
		"UPDATE friend_requests SET status = 'declined', responded_at = CURRENT_TIMESTAMP "+
			"WHERE id = ? AND to_user_id = ? AND status = 'pending'", id, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "拒绝申请失败")
		return
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		platform.WriteError(w, http.StatusNotFound, "申请不存在或已处理")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func HandleListFriends(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	rows, err := platform.DB.Query(
		`SELECT u.id, u.account, `+profile.DisplayNameExpr+`, COALESCE(fr.remark, '')
		   FROM friendships f
		   JOIN users u ON u.id = f.friend_id
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE f.user_id = ?
		  ORDER BY u.account`, me, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取好友失败")
		return
	}
	defer rows.Close()

	out := make([]friendUser, 0)
	for rows.Next() {
		var u friendUser
		if err := rows.Scan(&u.ID, &u.Account, &u.Name, &u.Remark); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取好友失败")
			return
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取好友失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// handleRemoveFriend 解除双向好友关系，并撤销双方之间的合约分享。
func HandleRemoveFriend(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	friendID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, "好友 ID 无效")
		return
	}

	today := platform.TodayDate()
	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		"DELETE FROM friendships WHERE (user_id = ? AND friend_id = ?) OR (user_id = ? AND friend_id = ?)",
		me, friendID, friendID, me,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	if _, err := tx.Exec(
		`DELETE cs FROM contract_shares cs JOIN contracts c ON c.id = cs.contract_id
		  WHERE (c.user_id = ? AND cs.user_id = ?) OR (c.user_id = ? AND cs.user_id = ?)`,
		me, friendID, friendID, me,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}

	// 解除好友会自动解除双方的互相监督关系（次日生效），并通知对方。
	type mutualNotice struct {
		kind             string
		endedTitle       string
		friendContractID int64
		effectiveTo      time.Time
	}
	notices := make([]mutualNotice, 0)
	rows, err := tx.Query(
		`SELECT `+mutual.MutualSelect+` FROM mutual_supervisions
		  WHERE ((user_a_id = ? AND user_b_id = ?) OR (user_a_id = ? AND user_b_id = ?))
		    AND status IN (?, ?) FOR UPDATE`,
		me, friendID, friendID, me, mutual.MutualStatusPending, mutual.MutualStatusActive,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	rels := make([]*mutual.MutualRelation, 0)
	for rows.Next() {
		rel, err := mutual.ScanMutualRelation(rows)
		if err != nil {
			rows.Close()
			platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
			return
		}
		rels = append(rels, rel)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}
	rows.Close()
	for _, rel := range rels {
		myContractID := rel.ContractForUser(me)
		friendContractID := rel.ContractForUser(friendID)
		title := ""
		if c, err := mutual.LoadMutualContractInfo(tx, myContractID); err == nil {
			title = c.Title
		}
		if rel.Status == mutual.MutualStatusPending {
			if _, err := tx.Exec(
				`UPDATE mutual_supervisions
				    SET status = ?, ended_at = CURRENT_TIMESTAMP, ended_by = ?, end_reason = ?
				  WHERE id = ? AND status = ?`,
				mutual.MutualStatusCancelled, me, mutual.MutualReasonUnfriend, rel.ID, mutual.MutualStatusPending,
			); err != nil {
				platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
				return
			}
			notices = append(notices, mutualNotice{
				kind: "cancelled", endedTitle: title, friendContractID: friendContractID, effectiveTo: today,
			})
			continue
		}
		if _, err := tx.Exec(
			`UPDATE mutual_supervisions
			    SET status = ?, effective_to = ?, ended_at = CURRENT_TIMESTAMP, ended_by = ?, end_reason = ?
			  WHERE id = ? AND status = ?`,
			mutual.MutualStatusEnded, today.Format("2006-01-02"), me, mutual.MutualReasonUnfriend, rel.ID, mutual.MutualStatusActive,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
			return
		}
		notices = append(notices, mutualNotice{
			kind: "ended", endedTitle: title, friendContractID: friendContractID, effectiveTo: today,
		})
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "解除好友失败")
		return
	}

	account := auth.CurrentAuth(r).Account
	for _, n := range notices {
		if n.kind == "ended" {
			mutual.NotifyMutualEnded(friendID, me, n.friendContractID, account, n.endedTitle,
				mutual.MutualReasonUnfriend, n.effectiveTo, today)
		} else {
			notify.CreateNotification(friendID, "mutual_cancelled", notify.SeverityInfo, me, n.friendContractID,
				fmt.Sprintf("%s 解除了好友关系，互相监督邀请已取消。", notify.ActorText(account)))
		}
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func AreFriends(a, b int64) (bool, error) {
	var n int
	err := platform.DB.QueryRow(
		"SELECT COUNT(*) FROM friendships WHERE user_id = ? AND friend_id = ?", a, b,
	).Scan(&n)
	return n > 0, err
}
