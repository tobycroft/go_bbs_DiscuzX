package controller

import (
	"strings"
	"testing"
	"time"
)

func newTestHub() *notificationHub {
	h := &notificationHub{
		subscribers: make(map[int64]map[chan string]struct{}),
		origin:      "test",
	}
	// 跳过 Redis 订阅，只验证进程内分发。
	h.startOnce.Do(func() {})
	return h
}

func TestSSEFrame(t *testing.T) {
	frame := sseFrame("notification", map[string]interface{}{
		"unread": 3,
		"item":   map[string]interface{}{"content": "hello"},
	})
	if !strings.HasPrefix(frame, "event: notification\n") {
		t.Fatalf("unexpected event line: %q", frame)
	}
	if !strings.Contains(frame, `"unread":3`) || !strings.Contains(frame, `"content":"hello"`) {
		t.Fatalf("unexpected data payload: %q", frame)
	}
	if !strings.HasSuffix(frame, "\n\n") {
		t.Fatalf("SSE frame must end with blank line: %q", frame)
	}
}

func TestNotificationHubDeliverAndUnsubscribe(t *testing.T) {
	h := newTestHub()
	ch, unsubscribe := h.subscribe(42)
	other, unsubOther := h.subscribe(43)
	defer unsubOther()

	h.deliver(42, "event: unread\ndata: {\"count\":1}\n\n")
	select {
	case got := <-ch:
		if got != "event: unread\ndata: {\"count\":1}\n\n" {
			t.Fatalf("unexpected frame: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("subscriber did not receive frame")
	}
	select {
	case got := <-other:
		t.Fatalf("other user received frame: %q", got)
	default:
	}

	unsubscribe()
	h.deliver(42, "event: unread\ndata: {\"count\":2}\n\n")
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after unsubscribe")
	}
}

func TestNotificationHubSlowSubscriberDoesNotBlock(t *testing.T) {
	h := newTestHub()
	// 缓冲区满后应丢弃事件，而不是阻塞业务写入。
	ch, unsubscribe := h.subscribe(7)
	defer unsubscribe()
	for i := 0; i < 64; i++ {
		h.deliver(7, sseFrame("notification", map[string]interface{}{"i": i}))
	}
	if len(ch) != 32 {
		t.Fatalf("expected bounded queue of 32, got %d", len(ch))
	}
}
