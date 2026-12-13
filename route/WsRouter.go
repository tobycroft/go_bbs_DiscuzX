package route

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	Net "github.com/tobycroft/TuuzNet"
	chatmodel "main.go/app/v1/chat/model"
	"main.go/common/BaseModel/TokenModel"
	"main.go/tuuz/RET"
)

type wsIncoming struct {
	Route   string `json:"route"`
	UID     string `json:"uid"`
	Token   string `json:"token"`
	ToUID   int64  `json:"to_uid"`
	Content string `json:"content"`
}

var (
	wsMu      sync.Mutex
	wsWriteMu sync.Mutex
	wsClients = map[*websocket.Conn]int64{}
)

func bindWSConn(conn *websocket.Conn, uid int64) {
	wsMu.Lock()
	wsClients[conn] = uid
	wsMu.Unlock()
}

func unbindWSConn(conn *websocket.Conn) {
	wsMu.Lock()
	delete(wsClients, conn)
	wsMu.Unlock()
}

func wsUID(conn *websocket.Conn) (int64, bool) {
	wsMu.Lock()
	uid, ok := wsClients[conn]
	wsMu.Unlock()
	return uid, ok
}

func pushWS(uid int64, payload string) {
	if uid <= 0 || payload == "" {
		return
	}
	wsMu.Lock()
	conns := make([]*websocket.Conn, 0, 2)
	for conn, u := range wsClients {
		if u == uid {
			conns = append(conns, conn)
		}
	}
	wsMu.Unlock()
	for _, conn := range conns {
		pushWSToConn(conn, payload)
	}
}

func MainWsRouter() {
	for data := range Net.WsServer_ReadChannel {
		if !data.Status || data.Type == websocket.CloseMessage || data.Type == -1 {
			unbindWSConn(data.Conn)
			continue
		}
		handleWSMessage(data)
	}
}

func handleWSMessage(data Net.WsData) {
	var in wsIncoming
	if err := json.Unmarshal(data.Message, &in); err != nil {
		pushWSToConn(data.Conn, RET.Ws_succ2("chat", "chat.error", 400, nil, "消息格式错误"))
		return
	}
	switch in.Route {
	case "login":
		loginWS(data.Conn, in)
	case "ping":
		pushWSToConn(data.Conn, RET.Ws_succ2("chat", "pong", 0, nil, "ok"))
	case "chat.send":
		sendChatWS(data.Conn, in)
	default:
		pushWSToConn(data.Conn, RET.Ws_succ2("chat", "chat.error", 404, nil, "未知消息类型"))
	}
}

func loginWS(conn *websocket.Conn, in wsIncoming) {
	uid, err := strconv.ParseInt(in.UID, 10, 64)
	if err != nil || uid <= 0 || in.Token == "" || len(TokenModel.Api_find(in.UID, in.Token)) == 0 {
		pushWSToConn(conn, RET.Ws_succ2("chat", "chat.error", 401, nil, "鉴权失败"))
		return
	}
	bindWSConn(conn, uid)
	pushWSToConn(conn, RET.Ws_succ2("chat", "login", 0, map[string]interface{}{"uid": uid}, "ok"))
}

func sendChatWS(conn *websocket.Conn, in wsIncoming) {
	uid, ok := wsUID(conn)
	if !ok {
		pushWSToConn(conn, RET.Ws_succ2("chat", "chat.error", 401, nil, "请先登录"))
		return
	}
	if !chatmodel.IsFriend(uid, in.ToUID) {
		pushWSToConn(conn, RET.Ws_succ2("chat", "chat.error", 403, nil, "只能和好友聊天"))
		return
	}
	content := strings.TrimSpace(in.Content)
	if content == "" || utf8.RuneCountInString(content) > 2000 {
		pushWSToConn(conn, RET.Ws_succ2("chat", "chat.error", 400, nil, "消息内容需为 1~2000 个字符"))
		return
	}
	msg := chatmodel.SaveMessage(uid, in.ToUID, content)
	if msg == nil {
		pushWSToConn(conn, RET.Ws_succ2("chat", "chat.error", 500, nil, "发送失败"))
		return
	}
	payload := RET.Ws_succ2("chat", "chat.message", 0, msg, "ok")
	pushWS(uid, payload)
	pushWS(in.ToUID, payload)
}

func pushWSToConn(conn *websocket.Conn, payload string) {
	if conn == nil || payload == "" {
		return
	}
	wsWriteMu.Lock()
	defer wsWriteMu.Unlock()
	_ = conn.WriteMessage(websocket.TextMessage, []byte(payload))
}
