package chat

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"checkin/internal/auth"
	"checkin/internal/platform"
)

const (
	sseHeartbeatInterval = 20 * time.Second
	sseClientBuffer      = 16
)

// sseHub 管理当前进程内的 SSE 连接；本期单实例部署，不做跨进程广播。
type sseHub struct {
	mu     sync.Mutex
	buffer int
	conns  map[int64]map[chan []byte]struct{}
}

func newSSEHub(buffer int) *sseHub {
	return &sseHub{buffer: buffer, conns: make(map[int64]map[chan []byte]struct{})}
}

var chatEvents = newSSEHub(sseClientBuffer)

func (h *sseHub) subscribe(userID int64) (<-chan []byte, func()) {
	ch := make(chan []byte, h.buffer)
	h.mu.Lock()
	if h.conns[userID] == nil {
		h.conns[userID] = make(map[chan []byte]struct{})
	}
	h.conns[userID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			conns, ok := h.conns[userID]
			if !ok {
				return
			}
			if _, exists := conns[ch]; exists {
				delete(conns, ch)
				close(ch)
			}
			if len(conns) == 0 {
				delete(h.conns, userID)
			}
		})
	}
	return ch, unsubscribe
}

// publish 向指定用户的所有在线连接推送事件；慢连接直接断开，不阻塞业务。
func (h *sseHub) publish(userIDs []int64, event string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		log.Printf("序列化 SSE 事件失败: %v", err)
		return
	}
	frame := append([]byte("event: "+event+"\ndata: "), data...)
	frame = append(frame, '\n', '\n')

	h.mu.Lock()
	defer h.mu.Unlock()
	for _, userID := range userIDs {
		conns, ok := h.conns[userID]
		if !ok {
			continue
		}
		for ch := range conns {
			select {
			case ch <- frame:
			default:
				// 浏览器会自动重连，并由前端重新拉取数据补齐。
				delete(conns, ch)
				close(ch)
			}
		}
		if len(conns) == 0 {
			delete(h.conns, userID)
		}
	}
}

// handleEvents 建立 SSE 长连接，推送新消息与撤回事件。
func HandleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		platform.WriteError(w, http.StatusInternalServerError, "当前环境不支持实时推送")
		return
	}
	me := auth.CurrentUser(r)
	ch, unsubscribe := chatEvents.subscribe(me)
	defer unsubscribe()

	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream; charset=utf-8")
	hdr.Set("Cache-Control", "no-cache, no-transform")
	hdr.Set("Connection", "keep-alive")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "retry: 3000\n\n")
	flusher.Flush()

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(frame); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			// 心跳时重新校验登录态：退出登录或改密后旧连接不会继续收消息。
			if u, ok := auth.SessionUser(r); !ok || u.ID != me {
				return
			}
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// publishMessageCreated 在消息事务提交后推给双方；peer 是按接收者视角计算的对方。
func publishMessageCreated(senderID, receiverID, conversationID int64, senderPeer chatPeerView, message chatMessageView) {
	receiverPeer, err := loadChatPeer(receiverID, senderID)
	if err != nil {
		log.Printf("读取 SSE 会话对象失败: %v", err)
		receiverPeer = chatPeerView{ID: senderID, IsFriend: senderPeer.IsFriend}
	}
	chatEvents.publish([]int64{senderID}, "message.created", map[string]any{
		"conversationId": conversationID,
		"peer":           senderPeer,
		"message":        message,
	})
	chatEvents.publish([]int64{receiverID}, "message.created", map[string]any{
		"conversationId": conversationID,
		"peer":           receiverPeer,
		"message":        message,
	})
}

func publishMessageRecalled(senderID, receiverID, conversationID, messageID, recalledAt int64) {
	chatEvents.publish([]int64{senderID}, "message.recalled", map[string]any{
		"conversationId": conversationID,
		"peerId":         receiverID,
		"messageId":      messageID,
		"recalledAt":     recalledAt,
	})
	chatEvents.publish([]int64{receiverID}, "message.recalled", map[string]any{
		"conversationId": conversationID,
		"peerId":         senderID,
		"messageId":      messageID,
		"recalledAt":     recalledAt,
	})
}
