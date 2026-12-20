package chat

import (
	"strings"
	"testing"
	"time"
)

func waitSSEFrame(t *testing.T, ch <-chan []byte) []byte {
	t.Helper()
	select {
	case frame, ok := <-ch:
		if !ok {
			t.Fatal("通道已关闭")
		}
		return frame
	case <-time.After(time.Second):
		t.Fatal("等待 SSE 帧超时")
		return nil
	}
}

func TestSSEHubPublish(t *testing.T) {
	h := newSSEHub(4)
	ch1, unsub1 := h.subscribe(1)
	defer unsub1()
	ch2, unsub2 := h.subscribe(2)
	defer unsub2()

	h.publish([]int64{1}, "message.created", map[string]any{"messageId": 7})
	frame := string(waitSSEFrame(t, ch1))
	if !strings.HasPrefix(frame, "event: message.created\ndata: ") {
		t.Fatalf("事件名或前缀错误: %q", frame)
	}
	if !strings.HasSuffix(frame, "\n\n") {
		t.Fatalf("帧应以空行结尾: %q", frame)
	}
	if !strings.Contains(frame, `"messageId":7`) {
		t.Fatalf("payload 不符合预期: %q", frame)
	}
	select {
	case f := <-ch2:
		t.Fatalf("用户 2 不应收到事件: %s", f)
	default:
	}
}

func TestSSEHubMultipleConnections(t *testing.T) {
	h := newSSEHub(4)
	ch1, unsub1 := h.subscribe(1)
	defer unsub1()
	ch2, unsub2 := h.subscribe(1)
	defer unsub2()

	h.publish([]int64{1}, "message.recalled", map[string]any{"messageId": 9})
	for i, ch := range []<-chan []byte{ch1, ch2} {
		frame := string(waitSSEFrame(t, ch))
		if !strings.Contains(frame, "event: message.recalled") || !strings.Contains(frame, `"messageId":9`) {
			t.Fatalf("连接 %d 收到的事件不符合预期: %q", i+1, frame)
		}
	}
}

func TestSSEHubSlowClientDropped(t *testing.T) {
	h := newSSEHub(1)
	ch, unsub := h.subscribe(1)
	defer unsub()

	h.publish([]int64{1}, "e", map[string]int{"n": 1})
	h.publish([]int64{1}, "e", map[string]int{"n": 2})

	first, ok := <-ch
	if !ok {
		t.Fatal("第一条事件应保留在缓冲中")
	}
	if !strings.Contains(string(first), `"n":1`) {
		t.Fatalf("第一条事件内容错误: %q", string(first))
	}
	if _, ok := <-ch; ok {
		t.Fatal("慢连接应被关闭")
	}

	done := make(chan struct{})
	go func() {
		h.publish([]int64{1}, "e", map[string]int{"n": 3})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("丢弃慢连接后 publish 不应阻塞")
	}

	ch2, unsub2 := h.subscribe(1)
	defer unsub2()
	h.publish([]int64{1}, "e", map[string]int{"n": 4})
	if frame := string(waitSSEFrame(t, ch2)); !strings.Contains(frame, `"n":4`) {
		t.Fatalf("重新订阅后未收到新事件: %q", frame)
	}
}

func TestSSEHubUnsubscribe(t *testing.T) {
	h := newSSEHub(2)
	ch, unsub := h.subscribe(1)
	unsub()
	unsub() // 幂等
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("取消订阅后通道应关闭")
		}
	case <-time.After(time.Second):
		t.Fatal("取消订阅后通道未关闭")
	}
}
