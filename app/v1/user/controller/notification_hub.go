package controller

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz/Redis"
)

const notificationStreamChannel = "notification_sse"

// notificationHubMessage 通过 Redis Pub/Sub 跨进程转发 SSE 帧；
// Origin 用于忽略本进程自己发布的消息，避免同一连接收到重复事件。
type notificationHubMessage struct {
	Origin string `json:"o"`
	UID    int64  `json:"u"`
	Frame  string `json:"f"`
}

type notificationHub struct {
	mu          sync.RWMutex
	subscribers map[int64]map[chan string]struct{}
	origin      string
	startOnce   sync.Once
}

var notificationEvents = &notificationHub{
	subscribers: make(map[int64]map[chan string]struct{}),
	origin:      fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano()),
}

// start 只启动一次 Redis 订阅，用于多实例部署时把通知广播到其它进程。
func (h *notificationHub) start() {
	h.startOnce.Do(func() {
		if !Redis.Available() {
			return
		}
		ch := Redis.PubSub{}.Subscribe(notificationStreamChannel)
		go func() {
			for msg := range ch {
				if msg == nil || msg.Payload == "" {
					continue
				}
				var m notificationHubMessage
				if err := sonic.UnmarshalString(msg.Payload, &m); err != nil {
					continue
				}
				if m.Origin == h.origin {
					continue
				}
				h.deliver(m.UID, m.Frame)
			}
		}()
	})
}

// subscribe 注册一个用户的 SSE 连接，返回消息通道与取消订阅函数。
func (h *notificationHub) subscribe(uid int64) (<-chan string, func()) {
	h.start()
	ch := make(chan string, 32)
	h.mu.Lock()
	set := h.subscribers[uid]
	if set == nil {
		set = make(map[chan string]struct{})
		h.subscribers[uid] = set
	}
	set[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if s, ok := h.subscribers[uid]; ok {
			delete(s, ch)
			if len(s) == 0 {
				delete(h.subscribers, uid)
			}
		}
		h.mu.Unlock()
		close(ch)
	}
}

// deliver 非阻塞投递给该用户的所有本地连接；慢客户端丢弃旧事件，避免拖慢业务请求。
func (h *notificationHub) deliver(uid int64, frame string) {
	h.mu.RLock()
	set := h.subscribers[uid]
	chans := make([]chan string, 0, len(set))
	for ch := range set {
		chans = append(chans, ch)
	}
	h.mu.RUnlock()
	for _, ch := range chans {
		select {
		case ch <- frame:
		default:
		}
	}
}

// publish 先本地投递保证单实例可用，再经 Redis 广播到其它实例。
func (h *notificationHub) publish(uid int64, event string, data interface{}) {
	if uid <= 0 {
		return
	}
	frame := sseFrame(event, data)
	if frame == "" {
		return
	}
	h.deliver(uid, frame)
	if !Redis.Available() {
		return
	}
	msg, err := sonic.MarshalString(notificationHubMessage{
		Origin: h.origin,
		UID:    uid,
		Frame:  frame,
	})
	if err != nil {
		return
	}
	_ = Redis.PubSub{}.Publish(notificationStreamChannel, msg)
}

// sseFrame 生成标准 SSE 帧；data 为 JSON 字符串。
func sseFrame(event string, data interface{}) string {
	payload, err := sonic.MarshalString(data)
	if err != nil {
		return ""
	}
	payload = strings.ReplaceAll(payload, "\n", "\\n")
	return fmt.Sprintf("event: %s\ndata: %s\n\n", event, payload)
}

// unreadNotificationCount 查询用户未读通知数。
func unreadNotificationCount(uid int64) int64 {
	v, _ := CommonModel.RawQueryValue(
		"SELECT COUNT(*) FROM bbs_notification WHERE uid = ? AND is_read = 0", uid)
	n, _ := toInt64(v)
	return n
}

// publishUnread 广播未读数变化（已读、全部已读时调用）。
func publishUnread(uid int64) {
	notificationEvents.publish(uid, "unread", map[string]interface{}{
		"count": unreadNotificationCount(uid),
	})
}

// publishNewNotification 写入 bbs_notification 后立即向该用户的 SSE 连接推送完整通知。
func publishNewNotification(toUID, actorUID int64, notifyType string, itemType, itemID, id int64, content string) {
	if toUID <= 0 {
		return
	}
	row := map[string]interface{}{
		"id":           id,
		"type":         notifyType,
		"actor_uid":    actorUID,
		"item_type":    itemType,
		"item_id":      itemID,
		"content":      content,
		"is_read":      0,
		"dateline":     time.Now().Format("2006-01-02 15:04:05"),
		"actor_name":   "",
		"actor_avatar": "",
	}
	if actorUID > 0 {
		rows, err := CommonModel.RawQuery(`SELECT m.username, COALESCE(p.avatar_hash,'') AS avatar_hash,
			COALESCE(p.avatar_url,'') AS avatar_url
			FROM bbs_member m LEFT JOIN bbs_member_profile p ON p.uid = m.uid
			WHERE m.uid = ? LIMIT 1`, actorUID)
		if err == nil && len(rows) > 0 {
			row["actor_name"] = str(rows[0]["username"])
			row["actor_avatar"] = AossTempUrl.GetAvatar(
				str(rows[0]["avatar_hash"]), str(rows[0]["avatar_url"]))
		}
	}
	notificationEvents.publish(toUID, "notification", map[string]interface{}{
		"item":   row,
		"unread": unreadNotificationCount(toUID),
	})
}
