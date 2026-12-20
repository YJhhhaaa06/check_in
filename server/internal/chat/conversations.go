package chat

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"checkin/internal/auth"
	"checkin/internal/platform"
	"checkin/internal/profile"
)

const (
	chatMessageMaxRunes = 2000
	chatRecallWindow    = 120 * time.Second
	chatPageDefault     = 30
	chatPageMax         = 100
)

// chatSendLimiter 复用的 5 分钟固定窗口限流器：每用户最多 60 条消息。
var chatSendLimiter = platform.NewAttemptLimiter(60)

// chatMessageSelect 统一列顺序，供 scanChatMessage 使用；
// 时间列为 UTC，用 DATE_FORMAT 读出字符串，避免驱动按 loc=Local 误转。
const chatMessageSelect = `conversation_id, id, sender_id, content, quote_message_id,
       CASE WHEN recalled_at IS NULL THEN 0 ELSE 1 END,
       DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s'),
       COALESCE(client_msg_id, '')`

type chatPeerView struct {
	ID       int64  `json:"id"`
	Account  string `json:"account"`
	Name     string `json:"name"`
	IsFriend bool   `json:"isFriend"`
}

type quotedMessageView struct {
	ID       int64  `json:"id"`
	SenderID int64  `json:"senderId"`
	Content  string `json:"content"`
	Recalled bool   `json:"recalled"`
}

type chatMessageView struct {
	ID          int64              `json:"id"`
	SenderID    int64              `json:"senderId"`
	Content     string             `json:"content"`
	Quoted      *quotedMessageView `json:"quoted"`
	Recalled    bool               `json:"recalled"`
	ClientMsgID string             `json:"clientMsgId,omitempty"`
	CreatedAt   int64              `json:"createdAt"`
}

type conversationView struct {
	ConversationID int64           `json:"conversationId"`
	Peer           chatPeerView    `json:"peer"`
	LastMessage    chatMessageView `json:"lastMessage"`
	Unread         int             `json:"unread"`
}

type conversationsView struct {
	Conversations []conversationView `json:"conversations"`
	UnreadTotal   int                `json:"unreadTotal"`
}

type chatThreadView struct {
	ConversationID int64             `json:"conversationId"`
	Peer           chatPeerView      `json:"peer"`
	Messages       []chatMessageView `json:"messages"`
	HasMore        bool              `json:"hasMore"`
}

type chatMessageRow struct {
	ConvID      int64
	ID          int64
	SenderID    int64
	Content     string
	QuoteID     sql.NullInt64
	Recalled    bool
	CreatedAt   string
	ClientMsgID string
}

type chatMessageKey struct {
	ConvID int64
	ID     int64
}

// ---------- 纯函数 ----------

// chatPair 将两个用户 ID 规范化成 (low, high)，与表上的 CHECK 约束保持一致。
func chatPair(a, b int64) (int64, int64) {
	if a < b {
		return a, b
	}
	return b, a
}

func normalizeMessageContent(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("消息不能为空")
	}
	if utf8.RuneCountInString(s) > chatMessageMaxRunes {
		return "", fmt.Errorf("消息过长（最多 %d 字）", chatMessageMaxRunes)
	}
	return s, nil
}

func normalizeClientMsgID(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if utf8.RuneCountInString(s) > 64 {
		return "", errors.New("请求格式错误")
	}
	return s, nil
}

// canRecall 以秒级精度判断是否仍在撤回窗口内（含 120 秒边界）。
// 消息时间以秒级 DATETIME 存储，当前时间也截断到秒，避免纳秒让边界提前关闭。
func canRecall(createdAt, now time.Time) bool {
	return now.UTC().Truncate(time.Second).Sub(createdAt.UTC().Truncate(time.Second)) <= chatRecallWindow
}

// ---------- 查询辅助 ----------

func parsePeerPath(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("peerId"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func scanChatMessage(s platform.RowScanner) (chatMessageRow, error) {
	var row chatMessageRow
	var recalled int
	if err := s.Scan(
		&row.ConvID, &row.ID, &row.SenderID, &row.Content, &row.QuoteID,
		&recalled, &row.CreatedAt, &row.ClientMsgID,
	); err != nil {
		return row, err
	}
	row.Recalled = recalled == 1
	return row, nil
}

func loadChatPeer(viewerID, peerID int64) (chatPeerView, error) {
	var p chatPeerView
	var isFriend int
	err := platform.DB.QueryRow(
		`SELECT u.id, COALESCE(u.account, ''), `+profile.DisplayNameExpr+`,
		        CASE WHEN EXISTS (
		          SELECT 1 FROM friendships f WHERE f.user_id = ? AND f.friend_id = u.id
		        ) THEN 1 ELSE 0 END
		   FROM users u
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE u.id = ?`, viewerID, viewerID, peerID,
	).Scan(&p.ID, &p.Account, &p.Name, &isFriend)
	if err != nil {
		return p, err
	}
	p.IsFriend = isFriend == 1
	return p, nil
}

func findConversationID(low, high int64) (int64, error) {
	var id int64
	err := platform.DB.QueryRow(
		"SELECT id FROM chat_conversations WHERE user_low_id = ? AND user_high_id = ?", low, high,
	).Scan(&id)
	return id, err
}

// buildChatMessageViews 组装消息视图，并批量解析被引用消息。
// 被引用消息只在同一会话内匹配，找不到或已撤回时按「原消息已撤回」兜底。
func buildChatMessageViews(rows []chatMessageRow) ([]chatMessageView, error) {
	quoted := make(map[chatMessageKey]quotedMessageView)
	ids := make([]int64, 0)
	seen := make(map[int64]bool)
	for _, row := range rows {
		if row.QuoteID.Valid && !seen[row.QuoteID.Int64] {
			seen[row.QuoteID.Int64] = true
			ids = append(ids, row.QuoteID.Int64)
		}
	}
	if len(ids) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		qrows, err := platform.DB.Query(
			`SELECT conversation_id, id, sender_id, content,
			        CASE WHEN recalled_at IS NULL THEN 0 ELSE 1 END
			   FROM chat_messages
			  WHERE id IN (`+placeholders+`)`, args...,
		)
		if err != nil {
			return nil, err
		}
		defer qrows.Close()
		for qrows.Next() {
			var q quotedMessageView
			var key chatMessageKey
			var recalled int
			if err := qrows.Scan(&key.ConvID, &q.ID, &q.SenderID, &q.Content, &recalled); err != nil {
				return nil, err
			}
			q.Recalled = recalled == 1
			if q.Recalled {
				q.Content = ""
			}
			key.ID = q.ID
			quoted[key] = q
		}
		if err := qrows.Err(); err != nil {
			return nil, err
		}
	}

	out := make([]chatMessageView, 0, len(rows))
	for _, row := range rows {
		v := chatMessageView{
			ID:          row.ID,
			SenderID:    row.SenderID,
			Content:     row.Content,
			Recalled:    row.Recalled,
			ClientMsgID: row.ClientMsgID,
			CreatedAt:   platform.DBUnixFromUTC(row.CreatedAt),
		}
		if v.Recalled {
			v.Content = ""
		}
		if row.QuoteID.Valid {
			qid := row.QuoteID.Int64
			if q, ok := quoted[chatMessageKey{ConvID: row.ConvID, ID: qid}]; ok {
				qv := q
				v.Quoted = &qv
			} else {
				v.Quoted = &quotedMessageView{ID: qid, Content: "", Recalled: true}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// ---------- 接口 ----------

// handleListConversations 返回当前用户的会话列表，按最后一条消息 ID 倒序。
func HandleListConversations(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	rows, err := platform.DB.Query(
		`SELECT c.id, u.id, COALESCE(u.account, ''), `+profile.DisplayNameExpr+`,
		        CASE WHEN EXISTS (
		          SELECT 1 FROM friendships f WHERE f.user_id = ? AND f.friend_id = u.id
		        ) THEN 1 ELSE 0 END,
		        m.id, m.sender_id, m.content,
		        CASE WHEN m.recalled_at IS NULL THEN 0 ELSE 1 END,
		        m.quote_message_id,
		        DATE_FORMAT(m.created_at, '%Y-%m-%d %H:%i:%s'),
		        COALESCE(m.client_msg_id, ''),
		        (SELECT COUNT(*) FROM chat_messages um
		          WHERE um.conversation_id = c.id
		            AND um.id > cm.last_read_message_id
		            AND um.sender_id <> ?
		            AND um.recalled_at IS NULL)
		   FROM chat_members cm
		   JOIN chat_conversations c ON c.id = cm.conversation_id
		   JOIN chat_messages m ON m.id = c.last_message_id
		   JOIN users u ON u.id = CASE WHEN c.user_low_id = ? THEN c.user_high_id ELSE c.user_low_id END
		   LEFT JOIN friend_remarks fr ON fr.owner_id = ? AND fr.target_id = u.id
		  WHERE cm.user_id = ?
		  ORDER BY c.last_message_id DESC`, me, me, me, me, me,
	)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}
	defer rows.Close()

	type item struct {
		convID int64
		peer   chatPeerView
		last   chatMessageRow
		unread int
	}
	items := make([]item, 0)
	lastRows := make([]chatMessageRow, 0)
	for rows.Next() {
		var it item
		var isFriend, lastRecalled int
		var lastQuote sql.NullInt64
		if err := rows.Scan(
			&it.convID, &it.peer.ID, &it.peer.Account, &it.peer.Name, &isFriend,
			&it.last.ID, &it.last.SenderID, &it.last.Content, &lastRecalled, &lastQuote,
			&it.last.CreatedAt, &it.last.ClientMsgID, &it.unread,
		); err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
			return
		}
		it.peer.IsFriend = isFriend == 1
		it.last.ConvID = it.convID
		it.last.QuoteID = lastQuote
		it.last.Recalled = lastRecalled == 1
		items = append(items, it)
		lastRows = append(lastRows, it.last)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}
	rows.Close()

	lastViews, err := buildChatMessageViews(lastRows)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}
	out := conversationsView{Conversations: make([]conversationView, 0, len(items))}
	for i, it := range items {
		out.Conversations = append(out.Conversations, conversationView{
			ConversationID: it.convID,
			Peer:           it.peer,
			LastMessage:    lastViews[i],
			Unread:         it.unread,
		})
		out.UnreadTotal += it.unread
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

// handleListConversationMessages 返回与某位用户的会话历史，按消息 ID 游标分页。
func HandleListConversationMessages(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	peerID, ok := parsePeerPath(r)
	if !ok || peerID == me {
		platform.WriteError(w, http.StatusBadRequest, "会话对象无效")
		return
	}
	peer, err := loadChatPeer(me, peerID)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取会话失败")
		return
	}

	limit := chatPageDefault
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			platform.WriteError(w, http.StatusBadRequest, "参数无效")
			return
		}
		if n > chatPageMax {
			n = chatPageMax
		}
		limit = n
	}
	var before int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			platform.WriteError(w, http.StatusBadRequest, "参数无效")
			return
		}
		before = n
	}

	low, high := chatPair(me, peerID)
	convID, err := findConversationID(low, high)
	if err == sql.ErrNoRows {
		platform.WriteJSON(w, http.StatusOK, chatThreadView{
			ConversationID: 0,
			Peer:           peer,
			Messages:       []chatMessageView{},
			HasMore:        false,
		})
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取消息失败")
		return
	}

	query := "SELECT " + chatMessageSelect + " FROM chat_messages WHERE conversation_id = ?"
	args := []any{convID}
	if before > 0 {
		query += " AND id < ?"
		args = append(args, before)
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit+1)

	rows, err := platform.DB.Query(query, args...)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取消息失败")
		return
	}
	defer rows.Close()

	list := make([]chatMessageRow, 0, limit+1)
	for rows.Next() {
		row, err := scanChatMessage(rows)
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "读取消息失败")
			return
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取消息失败")
		return
	}
	rows.Close()

	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	views, err := buildChatMessageViews(list)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "读取消息失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, chatThreadView{
		ConversationID: convID,
		Peer:           peer,
		Messages:       views,
		HasMore:        hasMore,
	})
}

// handleSendChatMessage 发送纯文本消息；首次发送时懒创建会话。
func HandleSendChatMessage(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	peerID, ok := parsePeerPath(r)
	if !ok {
		platform.WriteError(w, http.StatusBadRequest, "会话对象无效")
		return
	}
	if peerID == me {
		platform.WriteError(w, http.StatusBadRequest, "不能给自己发消息")
		return
	}
	peer, err := loadChatPeer(me, peerID)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}

	var req struct {
		Content        string `json:"content"`
		QuoteMessageID int64  `json:"quoteMessageId"`
		ClientMsgID    string `json:"clientMsgId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		platform.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	content, err := normalizeMessageContent(req.Content)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !peer.IsFriend {
		platform.WriteError(w, http.StatusForbidden, "你们已不是好友，无法发送消息")
		return
	}
	if !chatSendLimiter.Allow(strconv.FormatInt(me, 10)) {
		platform.WriteError(w, http.StatusTooManyRequests, "发送过于频繁，请稍后再试")
		return
	}
	clientMsgID, err := normalizeClientMsgID(req.ClientMsgID)
	if err != nil {
		platform.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	defer tx.Rollback()

	low, high := chatPair(me, peerID)
	nowStr := platform.UTCNowString()
	if _, err := tx.Exec(
		`INSERT INTO chat_conversations (user_low_id, user_high_id, created_at)
		 VALUES (?, ?, ?)
		 ON DUPLICATE KEY UPDATE id = LAST_INSERT_ID(id)`, low, high, nowStr,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	var convID int64
	if err := tx.QueryRow(
		"SELECT id FROM chat_conversations WHERE user_low_id = ? AND user_high_id = ?", low, high,
	).Scan(&convID); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	if _, err := tx.Exec(
		`INSERT IGNORE INTO chat_members (conversation_id, user_id, last_read_message_id, joined_at)
		 VALUES (?, ?, 0, ?), (?, ?, 0, ?)`,
		convID, me, nowStr, convID, peerID, nowStr,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}

	// 幂等：相同客户端消息 ID 直接返回已有消息。
	if clientMsgID != "" {
		existing, err := scanChatMessage(tx.QueryRow(
			"SELECT "+chatMessageSelect+` FROM chat_messages
			  WHERE conversation_id = ? AND sender_id = ? AND client_msg_id = ?`,
			convID, me, clientMsgID,
		))
		if err == nil {
			if err := tx.Commit(); err != nil {
				platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
				return
			}
			views, err := buildChatMessageViews([]chatMessageRow{existing})
			if err != nil {
				platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
				return
			}
			platform.WriteJSON(w, http.StatusOK, map[string]any{"message": views[0]})
			return
		}
		if err != sql.ErrNoRows {
			platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
			return
		}
	}

	var quoteArg any
	if req.QuoteMessageID != 0 {
		if req.QuoteMessageID < 0 {
			platform.WriteError(w, http.StatusBadRequest, "引用的消息不存在或已撤回")
			return
		}
		var quoteConvID int64
		var quoteRecalled int
		err := tx.QueryRow(
			`SELECT conversation_id, CASE WHEN recalled_at IS NULL THEN 0 ELSE 1 END
			   FROM chat_messages WHERE id = ?`, req.QuoteMessageID,
		).Scan(&quoteConvID, &quoteRecalled)
		if err == sql.ErrNoRows || (err == nil && (quoteConvID != convID || quoteRecalled == 1)) {
			platform.WriteError(w, http.StatusBadRequest, "引用的消息不存在或已撤回")
			return
		}
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
			return
		}
		quoteArg = req.QuoteMessageID
	}

	var clientArg any
	if clientMsgID != "" {
		clientArg = clientMsgID
	}
	createdAt := platform.UTCNowString()
	res, err := tx.Exec(
		`INSERT INTO chat_messages
		        (conversation_id, sender_id, content, quote_message_id, client_msg_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		convID, me, content, quoteArg, clientArg, createdAt,
	)
	if err != nil {
		if clientMsgID != "" && strings.Contains(err.Error(), "Duplicate entry") {
			_ = tx.Rollback()
			existing, loadErr := scanChatMessage(platform.DB.QueryRow(
				"SELECT "+chatMessageSelect+` FROM chat_messages
				  WHERE conversation_id = ? AND sender_id = ? AND client_msg_id = ?`,
				convID, me, clientMsgID,
			))
			if loadErr == nil {
				views, buildErr := buildChatMessageViews([]chatMessageRow{existing})
				if buildErr != nil {
					platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
					return
				}
				platform.WriteJSON(w, http.StatusOK, map[string]any{"message": views[0]})
				return
			}
		}
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	newID, err := res.LastInsertId()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	if _, err := tx.Exec(
		`UPDATE chat_conversations
		    SET last_message_id = GREATEST(COALESCE(last_message_id, 0), ?)
		  WHERE id = ?`, newID, convID,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}

	row := chatMessageRow{
		ConvID:      convID,
		ID:          newID,
		SenderID:    me,
		Content:     content,
		Recalled:    false,
		CreatedAt:   createdAt,
		ClientMsgID: clientMsgID,
	}
	if req.QuoteMessageID > 0 {
		row.QuoteID = sql.NullInt64{Int64: req.QuoteMessageID, Valid: true}
	}
	views, err := buildChatMessageViews([]chatMessageRow{row})
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "发送消息失败")
		return
	}
	publishMessageCreated(me, peerID, convID, peer, views[0])
	platform.WriteJSON(w, http.StatusCreated, map[string]any{"message": views[0]})
}

// handleReadConversation 把会话内当前所有消息标为已读。
func HandleReadConversation(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	peerID, ok := parsePeerPath(r)
	if !ok || peerID == me {
		platform.WriteError(w, http.StatusBadRequest, "会话对象无效")
		return
	}
	if _, err := loadChatPeer(me, peerID); err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "用户不存在")
		return
	} else if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "标记已读失败")
		return
	}

	low, high := chatPair(me, peerID)
	convID, err := findConversationID(low, high)
	if err == sql.ErrNoRows {
		platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "标记已读失败")
		return
	}

	var maxID int64
	if err := platform.DB.QueryRow(
		"SELECT COALESCE(MAX(id), 0) FROM chat_messages WHERE conversation_id = ?", convID,
	).Scan(&maxID); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "标记已读失败")
		return
	}
	if _, err := platform.DB.Exec(
		`UPDATE chat_members
		    SET last_read_message_id = GREATEST(last_read_message_id, ?), last_read_at = ?
		  WHERE conversation_id = ? AND user_id = ?`,
		maxID, platform.UTCNowString(), convID, me,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "标记已读失败")
		return
	}
	platform.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleRecallChatMessage 在 2 分钟内软撤回自己发送的消息，并清空原文。
func HandleRecallChatMessage(w http.ResponseWriter, r *http.Request) {
	me := auth.CurrentUser(r)
	peerID, ok := parsePeerPath(r)
	if !ok || peerID == me {
		platform.WriteError(w, http.StatusBadRequest, "会话对象无效")
		return
	}
	msgID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || msgID <= 0 {
		platform.WriteError(w, http.StatusBadRequest, "消息不存在")
		return
	}
	low, high := chatPair(me, peerID)
	convID, err := findConversationID(low, high)
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "消息不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}

	tx, err := platform.DB.Begin()
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}
	defer tx.Rollback()

	row, err := scanChatMessage(tx.QueryRow(
		"SELECT "+chatMessageSelect+" FROM chat_messages WHERE id = ? AND conversation_id = ? FOR UPDATE",
		msgID, convID,
	))
	if err == sql.ErrNoRows {
		platform.WriteError(w, http.StatusNotFound, "消息不存在")
		return
	}
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}
	if row.SenderID != me {
		platform.WriteError(w, http.StatusForbidden, "只能撤回自己的消息")
		return
	}
	if row.Recalled {
		_ = tx.Rollback()
		views, err := buildChatMessageViews([]chatMessageRow{row})
		if err != nil {
			platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
			return
		}
		platform.WriteJSON(w, http.StatusOK, map[string]any{"message": views[0]})
		return
	}

	created, err := platform.ParseDBUTC(row.CreatedAt)
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}
	now := time.Now().UTC()
	if !canRecall(created, now) {
		platform.WriteError(w, http.StatusBadRequest, "超过 2 分钟，无法撤回")
		return
	}
	recalledAt := now.Format(platform.UTCTimeLayout)
	if _, err := tx.Exec(
		"UPDATE chat_messages SET content = '', recalled_at = ? WHERE id = ?", recalledAt, msgID,
	); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}
	if err := tx.Commit(); err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}

	row.Content = ""
	row.Recalled = true
	views, err := buildChatMessageViews([]chatMessageRow{row})
	if err != nil {
		platform.WriteError(w, http.StatusInternalServerError, "撤回失败")
		return
	}
	publishMessageRecalled(me, peerID, convID, msgID, now.Unix())
	platform.WriteJSON(w, http.StatusOK, map[string]any{"message": views[0]})
}
