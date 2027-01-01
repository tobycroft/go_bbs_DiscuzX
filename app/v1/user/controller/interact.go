package controller

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
	usermodel "main.go/app/v1/user/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/CommonModel"
	"main.go/tuuz/RET"
)

func InteractController(route *gin.RouterGroup) {
	route.Use(BaseController.LoginedController())

	route.POST("/like", like)
	route.DELETE("/like", unlike)
	route.POST("/report", report)
	route.GET("/like/status", likeStatus)
	route.POST("/favorite", favorite)
	route.DELETE("/favorite", unfavorite)
	route.POST("/poke/:uid", poke)
	route.POST("/friend_apply/:uid", friendApply)
	route.PUT("/friend_apply/:id/accept", friendAccept)
	route.PUT("/friend_apply/:id/reject", friendReject)
	route.DELETE("/friend/:uid", friendRemove)
}

func headerUID(c *gin.Context) int64 {
	return headerUid(c)
}

// like 点赞：like_type 1=thread 2=post
func like(c *gin.Context) {
	uid := headerUID(c)
	likeType := InputToInt(c.PostForm("like_type"))
	itemID := InputToInt(c.PostForm("item_id"))
	if likeType < 1 || likeType > 2 || itemID <= 0 {
		RET.Fail(c, 400, nil, "参数错误")
		return
	}
	n, err := CommonModel.RawExec("INSERT IGNORE INTO bbs_like (uid, like_type, item_id, dateline) VALUES (?,?,?,NOW())", uid, likeType, itemID)
	if err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	if n > 0 {
		// 目标表计数冗余 +1
		bumpLikeCount(likeType, itemID, 1)
	}
	RET.Success(c, 0, map[string]interface{}{"liked": n > 0}, nil)
}

// unlike 取消点赞
func unlike(c *gin.Context) {
	uid := headerUID(c)
	likeType := InputToInt(c.PostForm("like_type"))
	itemID := InputToInt(c.PostForm("item_id"))
	if likeType < 1 || likeType > 2 || itemID <= 0 {
		RET.Fail(c, 400, nil, "参数错误")
		return
	}
	n, err := CommonModel.RawExec("DELETE FROM bbs_like WHERE uid = ? AND like_type = ? AND item_id = ?", uid, likeType, itemID)
	if err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	if n > 0 {
		bumpLikeCount(likeType, itemID, -1)
	}
	RET.Success(c, 0, map[string]interface{}{"liked": false}, nil)
}

// report 举报主题或楼层：同一用户对同一目标只保留一条待处理举报。
func report(c *gin.Context) {
	uid := headerUID(c)
	tid, tidErr := strconv.ParseInt(strings.TrimSpace(c.PostForm("tid")), 10, 64)
	pid, _ := strconv.ParseInt(strings.TrimSpace(c.PostForm("pid")), 10, 64)
	reason := strings.TrimSpace(c.PostForm("reason"))
	if tidErr != nil {
		tid = 0
	}
	if tid <= 0 || reason == "" {
		RET.Fail(c, 400, nil, "tid 与举报原因不能为空")
		return
	}
	thread := forummodel.Api_find_thread(tid)
	if thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return
	}
	fid, ok := forummodel.ToInt64Export(thread["fid"])
	if !ok || fid <= 0 {
		RET.Fail(c, 400, nil, "主题版块参数错误")
		return
	}
	if _, allowed := forummodel.ForumAccessLevel(uid, fid); !allowed {
		message, data := forummodel.ForumAccessDeniedReason(uid, fid)
		RET.Fail(c, 403, data, message)
		return
	}
	if forummodel.HasPendingReport(uid, tid, pid) {
		RET.Success(c, 0, nil, "已提交过举报，请等待处理")
		return
	}
	if !forummodel.CreateReport(uid, tid, pid, fid, reason) {
		RET.Fail(c, 500, nil, "举报提交失败")
		return
	}
	RET.Success(c, 0, nil, "举报已提交")
}

// likeStatus 查询当前用户是否已赞及目标点赞数。
func likeStatus(c *gin.Context) {
	uid := headerUID(c)
	likeType := InputToInt(c.Query("like_type"))
	itemID := InputToInt(c.Query("item_id"))
	if likeType < 1 || likeType > 2 || itemID <= 0 {
		RET.Fail(c, 400, nil, "参数错误")
		return
	}
	v, _ := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_like WHERE uid = ? AND like_type = ? AND item_id = ?", uid, likeType, itemID)
	likedCount, _ := toInt64E(v)
	countSQL := "SELECT likes FROM bbs_thread WHERE tid = ?"
	if likeType == 2 {
		countSQL = "SELECT likes FROM bbs_post WHERE pid = ?"
	}
	v, _ = CommonModel.RawQueryValue(countSQL, itemID)
	total, _ := toInt64E(v)
	RET.Success(c, 0, map[string]interface{}{"liked": likedCount > 0, "count": total}, nil)
}

func bumpLikeCount(likeType, itemID int64, delta int64) {
	switch likeType {
	case 1:
		_, _ = CommonModel.RawExec("UPDATE bbs_thread SET likes = likes + ? WHERE tid = ?", delta, itemID)
		// 热门主题按“浏览 + 点赞”排序，点赞后让首页看板缓存失效。
		forummodel.ScheduleDashboardRefresh()
	case 2:
		_, _ = CommonModel.RawExec("UPDATE bbs_post SET likes = likes + ? WHERE pid = ?", delta, itemID)
	}
}

// favorite 收藏：fav_type 1=thread
func favorite(c *gin.Context) {
	uid := headerUID(c)
	favType := InputToInt(c.PostForm("fav_type"))
	itemID := InputToInt(c.PostForm("item_id"))
	if favType != 1 || itemID <= 0 {
		RET.Fail(c, 400, nil, "参数错误")
		return
	}
	n, err := CommonModel.RawExec("INSERT IGNORE INTO bbs_favorite (uid, fav_type, item_id, dateline) VALUES (?,?,?,NOW())", uid, favType, itemID)
	if err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"faved": n > 0}, nil)
}

func unfavorite(c *gin.Context) {
	uid := headerUID(c)
	favType := InputToInt(c.PostForm("fav_type"))
	itemID := InputToInt(c.PostForm("item_id"))
	if favType != 1 || itemID <= 0 {
		RET.Fail(c, 400, nil, "参数错误")
		return
	}
	_, err := CommonModel.RawExec("DELETE FROM bbs_favorite WHERE uid = ? AND fav_type = ? AND item_id = ?", uid, favType, itemID)
	if err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"faved": false}, nil)
}

// poke 打招呼（upsert：保留最新状态）
func poke(c *gin.Context) {
	uid := headerUID(c)
	toUID, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil || toUID <= 0 {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	if toUID == uid {
		RET.Fail(c, 400, nil, "不能和自己打招呼")
		return
	}
	if _, err := CommonModel.RawExec(`INSERT INTO bbs_poke (uid, to_uid, type, dateline) VALUES (?,?,0,NOW())
		ON DUPLICATE KEY UPDATE type = 0, dateline = NOW()`, uid, toUID); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	// 通知对方
	notify(toUID, uid, "poke", 0, 0, "向你打了招呼")
	RET.Success(c, 0, nil, "招呼已发出")
}

// friendApply 好友申请
func friendApply(c *gin.Context) {
	uid := headerUID(c)
	toUID, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil || toUID <= 0 {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	if toUID == uid {
		RET.Fail(c, 400, nil, "不能添加自己为好友")
		return
	}
	// 已是好友直接返回
	n, _ := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_friend WHERE uid = ? AND friend_uid = ?", uid, toUID)
	if cnt, ok := n.(int64); ok && cnt > 0 {
		RET.Success(c, 0, nil, "已经是好友了")
		return
	}
	if !usermodel.AllowFriend(toUID) {
		RET.Fail(c, 403, nil, "对方不允许添加好友")
		return
	}
	message := strings.TrimSpace(c.PostForm("message"))
	if utf8.RuneCountInString(message) > 12 {
		RET.Fail(c, 400, nil, "申请内容最多 12 个字符")
		return
	}
	// 不重复发申请
	pending, _ := CommonModel.RawQueryValue("SELECT COUNT(*) FROM bbs_friend_apply WHERE uid = ? AND to_uid = ? AND status = 0", uid, toUID)
	if cnt, ok := pending.(int64); ok && cnt > 0 {
		RET.Success(c, 0, nil, "申请已在处理中")
		return
	}
	if _, err := CommonModel.RawExec("INSERT INTO bbs_friend_apply (uid, to_uid, message, status, dateline) VALUES (?,?,?,0,NOW())", uid, toUID, message); err != nil {
		RET.Fail(c, 500, nil, "发送失败")
		return
	}
	notify(toUID, uid, "friend_apply", 0, 0, "向你发来好友申请")
	RET.Success(c, 0, nil, "好友申请已发送")
}

// friendAccept 同意好友申请（双向写入）
func friendAccept(c *gin.Context) {
	uid := headerUID(c)
	applyID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "id 参数错误")
		return
	}
	apply, e := CommonModel.RawQuery("SELECT uid, to_uid FROM bbs_friend_apply WHERE id = ? AND status = 0", applyID)
	if e != nil || len(apply) == 0 {
		RET.Fail(c, 404, nil, "申请不存在或已处理")
		return
	}
	fromUID, _ := toInt64E(apply[0]["uid"])
	toUID, ok := toInt64E(apply[0]["to_uid"])
	if !ok || toUID != uid {
		RET.Fail(c, 403, nil, "无权处理该申请")
		return
	}
	if _, err := CommonModel.RawExec("INSERT IGNORE INTO bbs_friend (uid, friend_uid, dateline) VALUES (?,?,NOW()),(?,?,NOW())",
		uid, fromUID, fromUID, uid); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	_, _ = CommonModel.RawExec("UPDATE bbs_friend_apply SET status = 1, updated_at = NOW() WHERE id = ?", applyID)
	_, _ = CommonModel.RawExec("UPDATE bbs_member_count SET friends = friends + 1 WHERE uid = ? OR uid = ?", uid, fromUID)
	notify(fromUID, uid, "friend", 0, 0, "通过了你的好友申请")
	RET.Success(c, 0, nil, "已成为好友")
}

// friendReject 拒绝好友申请
func friendReject(c *gin.Context) {
	uid := headerUID(c)
	applyID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "id 参数错误")
		return
	}
	if _, err := CommonModel.RawExec("UPDATE bbs_friend_apply SET status = 2, updated_at = NOW() WHERE id = ? AND to_uid = ? AND status = 0", applyID, uid); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	RET.Success(c, 0, nil, "已拒绝")
}

// friendRemove 移除好友（双向删除）
func friendRemove(c *gin.Context) {
	uid := headerUID(c)
	toUID, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	affected, err := CommonModel.RawExec("DELETE FROM bbs_friend WHERE (uid = ? AND friend_uid = ?) OR (uid = ? AND friend_uid = ?)", uid, toUID, toUID, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	if affected > 0 {
		_, _ = CommonModel.RawExec("UPDATE bbs_member_count SET friends = GREATEST(friends - 1, 0) WHERE uid = ? OR uid = ?", uid, toUID)
	}
	RET.Success(c, 0, nil, "已移除好友")
}

// notify 写通知并通过 SSE 实时推送给接收者
func notify(toUID, actorUID int64, notifyType string, itemType, itemID int64, content string) {
	id, err := CommonModel.RawInsert(
		"INSERT INTO bbs_notification (uid, type, actor_uid, item_type, item_id, content, is_read, dateline) VALUES (?,?,?,?,?,?,0,NOW())",
		toUID, notifyType, actorUID, itemType, itemID, content)
	if err != nil || id <= 0 {
		return
	}
	publishNewNotification(toUID, actorUID, notifyType, itemType, itemID, id, content)
}

func toInt64E(v interface{}) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		return int64(x), true
	case []byte:
		var n int64
		for _, c := range string(x) {
			if c < '0' || c > '9' {
				return 0, false
			}
			n = n*10 + int64(c-'0')
		}
		return n, true
	}
	return 0, false
}
