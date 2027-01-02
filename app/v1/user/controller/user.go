package controller

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	adminmodel "main.go/app/v1/admin/model"
	authmodel "main.go/app/v1/auth/model"
	forummodel "main.go/app/v1/forum/model"
	usermodel "main.go/app/v1/user/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/TokenModel"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz/Input"
	"main.go/tuuz/RET"
)

// UserController 用户中心路由（公开的 space/info 不挂登录态）
func UserController(route *gin.RouterGroup) {
	usermodel.EnsureTables()

	route.GET("/:uid", info)
	route.GET("/:uid/threads", space)
	// 帖子页作者卡异步补数据：一次批量查多个作者的主题/帖子数、积分与等级
	route.GET("/stats/:uids", statsBatch)
	// 原子化用户卡片：按 uid 独立缓存（Redis 优先），命中即取、未命中回源 MySQL。
	// 返回字段与 stats 兼容并额外含 username/group_name/avatar_url，前端一次补全作者卡。
	route.GET("/cards/:uids", cardsBatch)

	// 以下需要登录态
	authed := route.Group("", BaseController.LoginedController())
	{
		authed.GET("/profile", profile)
		authed.PUT("/profile", updateProfile)
		authed.PUT("/account/email", updateEmail)
		authed.PUT("/account/password", updatePassword)
		authed.GET("/passkeys", passkeys)
		authed.POST("/passkeys/options", passkeyRegisterOptions)
		authed.POST("/passkeys", passkeyRegister)
		authed.DELETE("/passkeys/:id", passkeyDelete)
		authed.POST("/avatar", avatar)
		authed.GET("/privacy", privacy)
		authed.PUT("/privacy", updatePrivacy)
		authed.GET("/history", history)
		authed.DELETE("/history", clearHistory)
		authed.DELETE("/history/:tid", clearHistoryOne)
		authed.GET("/threads", myThreads)
		authed.GET("/replies", myReplies)
		authed.GET("/favorites", myFavorites)
		authed.GET("/likes", myLikes)
		authed.GET("/friends", friends)
		authed.GET("/friend_applies/sent", sentFriendApplies)
		authed.GET("/friend_applies", friendApplies)
		authed.GET("/pokes", pokes)
		authed.GET("/credits", credits)
		authed.GET("/credits/summary", creditsSummary)
		authed.GET("/notifications", notifications)
		authed.GET("/notifications/unread", unread)
		authed.GET("/notifications/stream", notificationStream)
		authed.PUT("/notifications/read_all", readAll)
		authed.PUT("/notifications/:id/read", readOne)
	}
}

func publicUser(uid int64) map[string]interface{} {
	user := authmodel.Api_find(uid)
	if user == nil {
		return nil
	}
	return buildPublicUser(uid, user, authmodel.ProfileFind(uid))
}

// buildPublicUser 用已查出的会员行与资料行拼装公开资料，避免同一请求重复查库。
func buildPublicUser(uid int64, user, prof map[string]interface{}) map[string]interface{} {
	avatar := ""
	if prof != nil {
		avatar = AossTempUrl.GetAvatar(str(prof["avatar_hash"]), str(prof["avatar_url"]))
	}
	// 主题/帖子数按作者聚合统计（个人空间页展示）
	own := authorStats([]int64{uid})[strconv.FormatInt(uid, 10)]
	return map[string]interface{}{
		"uid":        user["uid"],
		"username":   user["username"],
		"group_name": user["group_name"],
		"credits":    user["credits"],
		"level":      adminmodel.LevelInfo(InputToInt(user["credits"]))["level"],
		"regdate":    user["regdate"],
		"threads":    own["threads"],
		"posts":      own["posts"],
		"replies":    own["replies"],
		"avatar_url": avatar,
		"bio":        profV(prof, "bio"),
		"location":   profV(prof, "location"),
		"gender":     profV(prof, "gender"),
		"birthday":   profV(prof, "birthday"),
	}
}

func profV(prof map[string]interface{}, key string) interface{} {
	if prof == nil {
		return nil
	}
	return prof[key]
}

func str(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// info 他人空间信息（含计数）
func info(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	u := publicUser(uid)
	if u == nil {
		RET.Fail(c, 404, nil, "用户不存在")
		return
	}
	RET.Success(c, 0, u, nil)
}

func toInt64(v interface{}) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float64:
		return int64(x), true
	}
	return 0, false
}

// space 他人主题列表
func space(c *gin.Context) {
	uid, err := strconv.ParseInt(c.Param("uid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "uid 参数错误")
		return
	}
	beforeTid := queryInt(c, "before_tid")
	list := forummodel.FilterVisibleThreads(BaseController.AuthUID(c), forummodel.Api_list_by_author(uid, beforeTid, 20))
	hasMore := false
	if len(list) >= 20 {
		hasMore = true
	}
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": hasMore}, nil)
}

// profile 当前用户完整信息
func profile(c *gin.Context) {
	uid := headerUid(c)
	if uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return
	}
	user := authmodel.Api_find(uid)
	if user == nil {
		RET.Fail(c, -1, "Auth_fail", "用户不存在")
		return
	}
	prof := authmodel.ProfileFind(uid)
	u := buildPublicUser(uid, user, prof)
	u["readme"] = profV(prof, "bio")
	u["email"] = user["email"]
	u["privacy"] = usermodel.GetPrivacy(uid)
	u["theme"] = usermodel.ProfileTheme(prof)
	// 一次权限快照同时得出管理员/超级版主/版主信息，避免逐项重复查角色表。
	snap := forummodel.RoleSnapshotOf(uid)
	u["is_admin"] = snap.IsAdmin
	u["is_super_admin"] = snap.IsSuperAdmin
	u["is_super_moderator"] = snap.IsSuperModerator
	fids := snap.ModeratorFIDs
	if fids == nil {
		fids = []int64{}
	}
	u["is_moderator"] = len(fids) > 0
	u["moderator_fids"] = fids
	u["can_manage_reports"] = snap.IsAdminOrSuper || len(fids) > 0
	RET.Success(c, 0, u, nil)
}

// updateProfile 更新资料
func updateProfile(c *gin.Context) {
	uid := headerUid(c)
	if uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return
	}
	data := map[string]interface{}{}
	if c.PostForm("gender") != "" {
		data["gender"] = InputToInt(c.PostForm("gender"))
	}
	if c.PostForm("location") != "" {
		data["location"] = c.PostForm("location")
	}
	if c.PostForm("bio") != "" {
		data["bio"] = c.PostForm("bio")
	}
	if c.PostForm("readme") != "" {
		data["bio"] = c.PostForm("readme")
	}
	if c.PostForm("birthday") != "" {
		data["birthday"] = c.PostForm("birthday")
	}
	theme, hasTheme := c.GetPostForm("theme")
	if len(data) == 0 && !hasTheme {
		RET.Fail(c, 400, nil, "没有需要更新的内容")
		return
	}
	if len(data) > 0 && !authmodel.ProfileUpdate(uid, data) {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	if len(data) > 0 {
		usermodel.InvalidateUserCard(uid)
	}
	if hasTheme {
		theme = strings.ToLower(strings.TrimSpace(theme))
		if theme != "" && theme != "default" && theme != "classic" {
			RET.Fail(c, 400, nil, "界面风格参数错误")
			return
		}
		if !usermodel.SetUserTheme(uid, theme) {
			RET.Fail(c, 500, nil, "保存失败")
			return
		}
	}
	RET.Success(c, 0, nil, "已保存")
}

// avatar 上传头像（前端上传后把临时地址与 hash 传过来落库）
func avatar(c *gin.Context) {
	uid := headerUid(c)
	if uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return
	}
	hash, ok := Input.Post("hash", c, false)
	if !ok || str(hash) == "" {
		RET.Fail(c, 400, nil, "缺少 hash 参数")
		return
	}
	url := c.PostForm("url")
	if !authmodel.ProfileUpdate(uid, map[string]interface{}{
		"avatar_hash": str(hash),
		"avatar_url":  str(url),
	}) {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	usermodel.InvalidateUserCard(uid)
	RET.Success(c, 0, map[string]interface{}{"avatar_url": AossTempUrl.GetAvatar(str(hash), str(url))}, "头像已更新")
}

// ---------- 我的列表 ----------

func myThreads(c *gin.Context) {
	uid := headerUid(c)
	list := forummodel.Api_list_by_author(uid, int64(queryInt(c, "before_tid")), 20)
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": len(list) >= 20}, nil)
}

func myReplies(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT p.pid, p.tid, t.title AS thread_title, p.dateline, LEFT(pf.content_text, 120) AS summary
		FROM bbs_post p
		LEFT JOIN bbs_postfield pf ON pf.pid = p.pid
		LEFT JOIN bbs_thread t ON t.tid = p.tid
		WHERE p.author_uid = ? AND p.position > 1
		ORDER BY p.pid DESC LIMIT 20`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows, "has_more": false}, nil)
}

func myFavorites(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT f.item_id AS tid, t.title, f.dateline
		FROM bbs_favorite f LEFT JOIN bbs_thread t ON t.tid = f.item_id
		WHERE f.uid = ? AND f.fav_type = 1
		ORDER BY f.id DESC LIMIT 50`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows}, nil)
}

func myLikes(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT l.item_id AS tid, t.title, t.fid, t.author_name,
		t.replies, t.views, t.likes, l.dateline
		FROM bbs_like l JOIN bbs_thread t ON t.tid = l.item_id
		WHERE l.uid = ? AND l.like_type = 1
		ORDER BY l.id DESC LIMIT 50`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows}, nil)
}

func updateEmail(c *gin.Context) {
	uid := headerUid(c)
	email := strings.TrimSpace(c.PostForm("email"))
	if email == "" || len(email) > 100 || !strings.Contains(email, "@") {
		RET.Fail(c, 400, nil, "邮箱格式不正确")
		return
	}
	if _, err := CommonModel.RawExec("UPDATE bbs_member SET email = ?, updated_at = NOW() WHERE uid = ?", email, uid); err != nil {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"email": email}, "邮箱已更新")
}

func updatePassword(c *gin.Context) {
	uid := headerUid(c)
	oldPassword := c.PostForm("old_password")
	newPassword := c.PostForm("new_password")
	if len(newPassword) < 6 {
		RET.Fail(c, 400, nil, "新密码至少 6 位")
		return
	}
	u := authmodel.Api_find(uid)
	if u == nil {
		RET.Fail(c, 404, nil, "用户不存在")
		return
	}
	hash, _ := u["password_hash"].(string)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldPassword)) != nil {
		RET.Fail(c, 400, nil, "原密码不正确")
		return
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		RET.Fail(c, 500, nil, "密码处理失败")
		return
	}
	if _, err := CommonModel.RawExec("UPDATE bbs_member SET password_hash = ?, updated_at = NOW() WHERE uid = ?", string(newHash), uid); err != nil {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	// 修改密码后失效该账号全部会话，避免旧 token 被继续使用。
	TokenModel.Api_delete(uid)
	RET.Success(c, 0, nil, "密码已更新")
}

func privacy(c *gin.Context) {
	uid := headerUid(c)
	RET.Success(c, 0, usermodel.GetPrivacy(uid), nil)
}

func updatePrivacy(c *gin.Context) {
	uid := headerUid(c)
	data := map[string]interface{}{}
	for _, key := range []string{"allow_search", "allow_friend", "show_online", "history_enabled"} {
		if v, ok := privacyFlag(c, key); ok {
			data[key] = v
		}
	}
	if !usermodel.UpdatePrivacy(uid, data) {
		RET.Fail(c, 500, nil, "保存失败")
		return
	}
	RET.Success(c, 0, usermodel.GetPrivacy(uid), "隐私设置已保存")
}

func privacyFlag(c *gin.Context, key string) (int64, bool) {
	v := c.PostForm(key)
	if v == "" {
		return 0, false
	}
	n := InputToInt(v)
	if n < 0 || n > 1 {
		return 0, false
	}
	return n, true
}

func history(c *gin.Context) {
	uid := headerUid(c)
	beforeTid := queryInt(c, "before_tid")
	limit := queryInt(c, "limit")
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	list := usermodel.HistoryList(uid, beforeTid, limit)
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": len(list) >= int(limit)}, nil)
}

func clearHistory(c *gin.Context) {
	uid := headerUid(c)
	if _, err := CommonModel.RawExec("DELETE FROM bbs_user_history WHERE uid = ?", uid); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	RET.Success(c, 0, nil, "浏览历史已清空")
}

func clearHistoryOne(c *gin.Context) {
	uid := headerUid(c)
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if _, err := CommonModel.RawExec("DELETE FROM bbs_user_history WHERE uid = ? AND tid = ?", uid, tid); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	RET.Success(c, 0, nil, "已删除")
}

func sentFriendApplies(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT a.id, a.to_uid, a.message, a.status, a.dateline, m.username AS target_name
		FROM bbs_friend_apply a LEFT JOIN bbs_member m ON m.uid = a.to_uid
		WHERE a.uid = ? ORDER BY a.id DESC LIMIT 50`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, rows, nil)
}

func friends(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT f.friend_uid, m.username AS friend_name, m.group_name,
		COALESCE(p.avatar_hash,'') AS avatar_hash, COALESCE(p.avatar_url,'') AS avatar_url
		FROM bbs_friend f
		LEFT JOIN bbs_member m ON m.uid = f.friend_uid
		LEFT JOIN bbs_member_profile p ON p.uid = f.friend_uid
		WHERE f.uid = ? ORDER BY f.id DESC LIMIT 200`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	// 头像换临时地址
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		r["friend_avatar"] = AossTempUrl.GetAvatar(str(r["avatar_hash"]), str(r["avatar_url"]))
		delete(r, "avatar_hash")
		delete(r, "avatar_url")
		out = append(out, r)
	}
	RET.Success(c, 0, out, nil)
}

func friendApplies(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT a.id, a.uid, a.message, a.dateline, m.username AS apply_name
		FROM bbs_friend_apply a LEFT JOIN bbs_member m ON m.uid = a.uid
		WHERE a.to_uid = ? AND a.status = 0 ORDER BY a.id DESC LIMIT 50`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, rows, nil)
}

func pokes(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT id, uid AS other_uid, '' AS direction, dateline FROM bbs_poke WHERE to_uid = ? ORDER BY id DESC LIMIT 50`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows}, nil)
}

func creditsSummary(c *gin.Context) {
	uid := headerUid(c)
	u := authmodel.Api_find(uid)
	if u == nil {
		RET.Fail(c, 404, nil, "用户不存在")
		return
	}
	RET.Success(c, 0, adminmodel.LevelInfo(InputToInt(u["credits"])), nil)
}

func credits(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT id, action, delta, credits_after, remark, dateline
		FROM bbs_credit_log WHERE uid = ? ORDER BY id DESC LIMIT 100`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"list": rows}, nil)
}

// ---------- 通知 ----------

func notifications(c *gin.Context) {
	uid := headerUid(c)
	rows, err := CommonModel.RawQuery(`SELECT n.id, n.type, n.actor_uid, n.item_type, n.item_id, n.content, n.is_read, n.dateline,
		m.username AS actor_name, COALESCE(p.avatar_hash,'') AS actor_hash, COALESCE(p.avatar_url,'') AS actor_avatar_url
		FROM bbs_notification n
		LEFT JOIN bbs_member m ON m.uid = n.actor_uid
		LEFT JOIN bbs_member_profile p ON p.uid = n.actor_uid
		WHERE n.uid = ? ORDER BY n.id DESC LIMIT 50`, uid)
	if err != nil {
		RET.Fail(c, 500, nil, "查询失败")
		return
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		r["actor_avatar"] = AossTempUrl.GetAvatar(str(r["actor_hash"]), str(r["actor_avatar_url"]))
		delete(r, "actor_hash")
		delete(r, "actor_avatar_url")
		out = append(out, r)
	}
	RET.Success(c, 0, map[string]interface{}{"list": out}, nil)
}

func unread(c *gin.Context) {
	uid := headerUid(c)
	RET.Success(c, 0, map[string]interface{}{"count": unreadNotificationCount(uid)}, nil)
}

// notificationStream 通过 SSE 实时推送通知与未读数。
// 鉴权沿用 uid/token 请求头（前端 fetch 流式读取，避免 token 出现在 URL 日志中）。
func notificationStream(c *gin.Context) {
	uid := headerUid(c)
	if uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return
	}
	ch, unsubscribe := notificationEvents.subscribe(uid)
	defer unsubscribe()

	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	// 建连后立即下发当前未读数，客户端无需额外轮询。
	if !writeSSEFrame(c.Writer, sseFrame("ready", map[string]interface{}{
		"count": unreadNotificationCount(uid),
	})) {
		return
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.Request.Context().Done():
			return
		case frame, ok := <-ch:
			if !ok || !writeSSEFrame(c.Writer, frame) {
				return
			}
		case <-ticker.C:
			if !writeSSEFrame(c.Writer, ": ping\n\n") {
				return
			}
		}
	}
}

func writeSSEFrame(w gin.ResponseWriter, frame string) bool {
	if frame == "" {
		return true
	}
	if _, err := w.WriteString(frame); err != nil {
		return false
	}
	w.Flush()
	return true
}

func readAll(c *gin.Context) {
	uid := headerUid(c)
	if _, err := CommonModel.RawExec("UPDATE bbs_notification SET is_read = 1 WHERE uid = ?", uid); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	publishUnread(uid)
	RET.Success(c, 0, nil, "已全部标记为已读")
}

func readOne(c *gin.Context) {
	uid := headerUid(c)
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "id 参数错误")
		return
	}
	if _, err := CommonModel.RawExec("UPDATE bbs_notification SET is_read = 1 WHERE uid = ? AND id = ?", uid, id); err != nil {
		RET.Fail(c, 500, nil, "操作失败")
		return
	}
	publishUnread(uid)
	RET.Success(c, 0, nil, "已读")
}

// ---------- 工具 ----------

func headerUid(c *gin.Context) int64 {
	uid, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	if err != nil {
		return 0
	}
	return uid
}

// InputToStr 任意输入转字符串
func InputToStr(v interface{}) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
}

func queryInt(c *gin.Context, key string) int64 {
	n, _ := strconv.ParseInt(c.Query(key), 10, 64)
	return n
}

// cardsBatch 原子化用户卡片接口：uids 逗号分隔（最多 50 个）。
// 每个 uid 独立缓存，命中走 Redis，未命中批量回源 MySQL 后写缓存。
func cardsBatch(c *gin.Context) {
	uids := parseUIDsParam(c.Param("uids"), 50)
	RET.Success(c, 0, usermodel.LoadUserCards(uids), nil)
}

// parseUIDsParam 解析逗号分隔 uid，去重、过滤非法值、限制数量。
func parseUIDsParam(raw string, max int) []int64 {
	uids := make([]int64, 0, max)
	seen := make(map[int64]bool, max)
	for _, part := range strings.Split(raw, ",") {
		uid, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || uid <= 0 || seen[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
		if len(uids) >= max {
			break
		}
	}
	return uids
}

// statsBatch 帖子页作者信息卡使用：uids 逗号分隔（最多 50 个）。
// 主题数/帖子数需要 COUNT，按作者聚合一次查完，避免每层楼各打一个请求。
func statsBatch(c *gin.Context) {
	uids := make([]int64, 0, 20)
	seen := make(map[int64]bool, 20)
	for _, part := range strings.Split(c.Param("uids"), ",") {
		uid, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || uid <= 0 || seen[uid] {
			continue
		}
		seen[uid] = true
		uids = append(uids, uid)
		if len(uids) >= 50 {
			break
		}
	}
	RET.Success(c, 0, authorStats(uids), nil)
}

// authorStats 汇总作者的 主题数/帖子数/积分/等级；空入参返回空表。
func authorStats(uids []int64) map[string]map[string]interface{} {
	out := make(map[string]map[string]interface{}, len(uids))
	if len(uids) == 0 {
		return out
	}
	parts := make([]string, 0, len(uids))
	for _, uid := range uids {
		parts = append(parts, strconv.FormatInt(uid, 10))
	}
	in := strings.Join(parts, ",")
	threads := countByAuthor("bbs_thread", in, " AND displayorder >= 0")
	posts := countByAuthor("bbs_post", in, "")
	rows, _ := CommonModel.RawQuery("SELECT uid, group_name, credits FROM bbs_member WHERE uid IN (" + in + ")")
	for _, row := range rows {
		uid := InputToInt(row["uid"])
		out[strconv.FormatInt(uid, 10)] = authorStatItem(uid, str(row["group_name"]), InputToInt(row["credits"]), threads[uid], posts[uid])
	}
	// 会员表没记录（被删号等）但仍有发帖时也返回，避免前端一直显示 0
	for _, uid := range uids {
		key := strconv.FormatInt(uid, 10)
		if _, ok := out[key]; ok {
			continue
		}
		out[key] = authorStatItem(uid, "", 0, threads[uid], posts[uid])
	}
	return out
}

func authorStatItem(uid int64, group string, credits, threads, posts int64) map[string]interface{} {
	level := adminmodel.LevelInfo(credits)
	levelNum := InputToInt(level["level"])
	if group == "" {
		group = "会员"
	}
	// Discuz 语境下 帖子 = 主题 + 回复
	replies := posts - threads
	if replies < 0 {
		replies = 0
	}
	return map[string]interface{}{
		"uid":            uid,
		"group_name":     group,
		"credits":        credits,
		"threads":        threads,
		"posts":          posts,
		"replies":        replies,
		"group_level":    levelNum,
		"level_name":     "LV" + strconv.FormatInt(levelNum, 10),
		"level_progress": InputToInt(level["progress"]),
		"level_next":     InputToInt(level["need"]),
	}
}

// countByAuthor 按作者聚合条数，extra 追加附加过滤（如未删除）。
func countByAuthor(table, in, extra string) map[int64]int64 {
	out := make(map[int64]int64, 16)
	rows, err := CommonModel.RawQuery("SELECT author_uid AS uid, COUNT(*) AS c FROM " + table + " WHERE author_uid IN (" + in + ")" + extra + " GROUP BY author_uid")
	if err != nil {
		return out
	}
	for _, row := range rows {
		out[InputToInt(row["uid"])] = InputToInt(row["c"])
	}
	return out
}

func InputToInt(v interface{}) int64 {
	n, _ := strconv.ParseInt(InputToStr(v), 10, 64)
	return n
}
