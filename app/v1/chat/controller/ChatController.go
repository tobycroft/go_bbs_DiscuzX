package controller

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	chatmodel "main.go/app/v1/chat/model"
	"main.go/common/BaseController"
	"main.go/tuuz/RET"
)

func ChatController(route *gin.RouterGroup) {
	chatmodel.EnsureTables()
	authed := route.Group("", BaseController.LoginedController())
	{
		authed.GET("/messages", messages)
		authed.POST("/message", send)
	}
}

func messages(c *gin.Context) {
	uid := chatUID(c)
	peerUID, err := strconv.ParseInt(c.Query("peer_uid"), 10, 64)
	if err != nil || !chatmodel.IsFriend(uid, peerUID) {
		RET.Fail(c, 400, nil, "peer_uid 参数错误或不是好友")
		return
	}
	beforeID, _ := strconv.ParseInt(c.Query("before_id"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	chatmodel.MarkRead(uid, peerUID)
	list := chatmodel.History(uid, peerUID, beforeID, limit)
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": len(list) >= int(limitWithDefault(limit))}, nil)
}

func send(c *gin.Context) {
	uid := chatUID(c)
	peerUID, err := strconv.ParseInt(c.PostForm("peer_uid"), 10, 64)
	if err != nil || !chatmodel.IsFriend(uid, peerUID) {
		RET.Fail(c, 400, nil, "peer_uid 参数错误或不是好友")
		return
	}
	content := strings.TrimSpace(c.PostForm("content"))
	if content == "" || utf8.RuneCountInString(content) > 2000 {
		RET.Fail(c, 400, nil, "消息内容需为 1~2000 个字符")
		return
	}
	msg := chatmodel.SaveMessage(uid, peerUID, content)
	if msg == nil {
		RET.Fail(c, 500, nil, "发送失败")
		return
	}
	RET.Success(c, 0, msg, nil)
}

func chatUID(c *gin.Context) int64 {
	uid, _ := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	return uid
}

func limitWithDefault(limit int64) int64 {
	if limit <= 0 || limit > 100 {
		return 30
	}
	return limit
}
