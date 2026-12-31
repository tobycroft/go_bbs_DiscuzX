package controller

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	authmodel "main.go/app/v1/auth/model"
	forummodel "main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz/Input"
	"main.go/tuuz/RET"
)

// ThreadWriteController 写操作路由（挂 LoginedController 的组调用）
func ThreadWriteController(route *gin.RouterGroup) {
	forummodel.EnsureForumSchema()
	route.Use(BaseController.LoginedController())

	route.POST("", create)
	route.POST("/:tid/reply", reply)
	route.PUT("/:tid", editThread)
	route.PUT("/:tid/move", moveThread)
	route.PUT("/forums/:fid/move-threads", moveForumThreads)
	route.PUT("/:tid/displayorder", stick)
	route.PUT("/:tid/digest", digest)
	route.PUT("/:tid/icon", setThreadIcon)
	route.DELETE("/:tid", remove)
}

func currentUser(c *gin.Context) (int64, string, bool) {
	uidStr := c.GetHeader("uid")
	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return 0, "", false
	}
	user := authmodel.Api_find(uid)
	if user == nil {
		RET.Fail(c, -1, "Auth_fail", "用户不存在")
		return 0, "", false
	}
	name, _ := user["username"].(string)
	return uid, name, true
}

// create 发表主题
func create(c *gin.Context) {
	uid, uname, ok := currentUser(c)
	if !ok {
		return
	}
	fid, ok := Input.Post("fid", c, false)
	if !ok {
		return
	}
	title, ok := Input.Post("title", c, false)
	if !ok {
		return
	}
	contentHTML, ok := Input.Post("content_html", c, false)
	if !ok {
		return
	}
	f, e := strconv.ParseInt(InputToStr(fid), 10, 64)
	if e != nil || f <= 0 {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	if required, allowed := forummodel.ForumPostLevel(uid, f); !allowed {
		RET.Fail(c, 403, map[string]interface{}{"post_level": required, "user_level": forummodel.UserLevel(uid)}, fmt.Sprintf("该版块需要 %d 级用户才能发帖", required))
		return
	}
	titleStr := strings.TrimSpace(InputToStr(title))
	if titleStr == "" || len(titleStr) > 90 {
		RET.Fail(c, 400, nil, "标题不能为空且不超过 90 字")
		return
	}
	htmlStr := forummodel.SanitizePostHTML(AossTempUrl.Canonicalize(InputToStr(contentHTML)))
	if len(htmlStr) > 300000 {
		RET.Fail(c, 400, nil, "正文过长")
		return
	}
	typeid, _ := strconv.ParseInt(c.PostForm("typeid"), 10, 64)
	typeName := ""
	readLevel, _ := strconv.ParseInt(c.PostForm("read_level"), 10, 64)
	if readLevel < 0 {
		readLevel = 0
	}
	maxLevel := forummodel.UserLevel(uid)
	if forummodel.IsAdminOrSuperModerator(uid) || forummodel.IsForumModerator(uid, f) {
		maxLevel = forummodel.MaxUserLevel
	}
	if readLevel > maxLevel {
		RET.Fail(c, 403, map[string]interface{}{"user_level": forummodel.UserLevel(uid), "max_read_level": maxLevel}, "阅读等级不能高于您的当前等级")
		return
	}
	auditStatus := int64(1)
	if forummodel.ForumAudit(f) && !forummodel.IsAdminOrSuperModerator(uid) && !forummodel.IsForumModerator(uid, f) {
		auditStatus = 0
	}
	// 「此帖仅作者可见」：回复内容仅楼主与管理人员可见。
	onlyAuthor := int64(0)
	if v, exists := c.GetPostForm("only_author"); exists {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true":
			onlyAuthor = 1
		}
	}

	tid, err2 := forummodel.Tx_create_thread(uid, uname, f, typeid, typeName, titleStr, htmlStr, stripTags(htmlStr), readLevel, auditStatus, onlyAuthor)
	if err2 != nil {
		RET.Fail(c, 500, nil, "发布失败，请稍后重试")
		return
	}
	echo := "发布成功"
	if auditStatus == 0 {
		echo = "发布成功，等待管理员审核"
	}
	forummodel.ScheduleDashboardRefresh()
	// 自己发的帖不算「别人发的新帖」，直接把本人的已读游标推到最新。
	forummodel.MarkForumRead(uid, f)
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "audit_status": auditStatus}, echo)
}

// reply 回帖
func reply(c *gin.Context) {
	uid, uname, ok := currentUser(c)
	if !ok {
		return
	}
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	contentHTML, ok := Input.Post("content_html", c, false)
	if !ok {
		return
	}
	htmlStr := forummodel.SanitizePostHTML(AossTempUrl.Canonicalize(InputToStr(contentHTML)))
	if len(stripTags(htmlStr)) < 1 && !strings.Contains(htmlStr, "<img") {
		RET.Fail(c, 400, nil, "回复内容不能为空")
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
	if required, allowed := forummodel.ForumAccessLevel(uid, fid); !allowed {
		RET.Fail(c, 403, map[string]interface{}{"view_level": required, "user_level": forummodel.UserLevel(uid)}, fmt.Sprintf("该版块需要 %d 级用户才能访问", required))
		return
	}
	if required, allowed := forummodel.ForumReplyLevel(uid, fid); !allowed {
		RET.Fail(c, 403, map[string]interface{}{"reply_level": required, "user_level": forummodel.UserLevel(uid)}, fmt.Sprintf("该版块需要 %d 级用户才能回帖", required))
		return
	}
	quotePid, _ := strconv.ParseInt(c.PostForm("quote_pid"), 10, 64)
	pid, err2 := forummodel.Tx_reply(tid, uid, uname, "", htmlStr, stripTags(htmlStr), quotePid, 0)
	if err2 != nil {
		RET.Fail(c, 500, nil, "回复失败，请稍后重试")
		return
	}
	forummodel.InvalidateThread(tid)
	forummodel.ScheduleDashboardRefresh()
	RET.Success(c, 0, map[string]interface{}{"pid": pid}, "回复成功")
}

func moveThread(c *gin.Context) {
	uid, _, ok := currentUser(c)
	if !ok {
		return
	}
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	thread := forummodel.Api_find_thread(tid)
	if thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return
	}
	fromFid, ok := forummodel.ToInt64Export(thread["fid"])
	if !ok || fromFid <= 0 {
		RET.Fail(c, 400, nil, "主题版块参数错误")
		return
	}
	var body map[string]interface{}
	if e := c.ShouldBindJSON(&body); e != nil {
		body = map[string]interface{}{}
	}
	toFid, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(body["fid"])), 10, 64)
	if toFid <= 0 {
		toFid, _ = strconv.ParseInt(c.PostForm("fid"), 10, 64)
	}
	if toFid <= 0 {
		toFid, _ = strconv.ParseInt(c.Query("fid"), 10, 64)
	}
	if !forummodel.CanMoveThreadTo(uid, fromFid, toFid) {
		RET.Fail(c, 403, nil, "无权把主题移动到该版块")
		return
	}
	if !forummodel.MoveThread(tid, fromFid, toFid) {
		RET.Fail(c, 400, nil, "移动失败")
		return
	}
	forummodel.InvalidateThread(tid)
	forummodel.ScheduleDashboardRefresh()
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "fid": toFid}, "主题已移动")
}

func moveForumThreads(c *gin.Context) {
	uid, _, ok := currentUser(c)
	if !ok {
		return
	}
	fromFid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil || fromFid <= 0 {
		RET.Fail(c, 400, nil, "版块参数错误")
		return
	}
	var body map[string]interface{}
	if e := c.ShouldBindJSON(&body); e != nil {
		body = map[string]interface{}{}
	}
	toFid, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(body["fid"])), 10, 64)
	if toFid <= 0 {
		toFid, _ = strconv.ParseInt(c.PostForm("fid"), 10, 64)
	}
	if toFid <= 0 {
		toFid, _ = strconv.ParseInt(c.Query("fid"), 10, 64)
	}
	if !forummodel.CanMoveThreadTo(uid, fromFid, toFid) {
		RET.Fail(c, 403, nil, "无权把该版块帖子移动到目标版块")
		return
	}
	count, err := forummodel.MoveForumThreads(fromFid, toFid)
	if err != nil {
		RET.Fail(c, 400, nil, "移动失败")
		return
	}
	forummodel.ScheduleDashboardRefresh()
	RET.Success(c, 0, map[string]interface{}{"count": count, "fid": toFid}, "帖子已移动")
}

// editThread 作者或版主编辑主题标题/分类/正文（首帖）。
func editThread(c *gin.Context) {
	uid, _, ok := currentUser(c)
	if !ok {
		return
	}
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if !forummodel.CanEditThread(uid, tid) {
		RET.Fail(c, 403, nil, "没有编辑该帖子的权限")
		return
	}
	titleStr := strings.TrimSpace(c.PostForm("title"))
	contentHTML := c.PostForm("content_html")
	if titleStr == "" && contentHTML == "" {
		RET.Fail(c, 400, nil, "没有需要更新的内容")
		return
	}
	if titleStr != "" && len(titleStr) > 90 {
		RET.Fail(c, 400, nil, "标题不能超过 90 字")
		return
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	if titleStr != "" {
		if _, err := CommonModel.RawExec("UPDATE bbs_thread SET title = ?, updated_at = ? WHERE tid = ?", titleStr, now, tid); err != nil {
			RET.Fail(c, 500, nil, "保存失败")
			return
		}
		if _, err := CommonModel.RawExec("UPDATE bbs_post SET subject = ? WHERE tid = ? AND position = 1", titleStr, tid); err != nil {
			RET.Fail(c, 500, nil, "保存失败")
			return
		}
	}
	if typeid := strings.TrimSpace(c.PostForm("typeid")); typeid != "" {
		if n, e := strconv.ParseInt(typeid, 10, 64); e == nil && n >= 0 {
			_, _ = CommonModel.RawExec("UPDATE bbs_thread SET typeid = ? WHERE tid = ?", n, tid)
		}
	}
	if contentHTML != "" {
		htmlStr := forummodel.SanitizePostHTML(AossTempUrl.Canonicalize(contentHTML))
		if len(htmlStr) > 300000 {
			RET.Fail(c, 400, nil, "正文过长")
			return
		}
		if _, err := CommonModel.RawExec("UPDATE bbs_threadfield SET content_html = ?, content_text = ? WHERE tid = ?", htmlStr, stripTags(htmlStr), tid); err != nil {
			RET.Fail(c, 500, nil, "保存失败")
			return
		}
		if _, err := CommonModel.RawExec("UPDATE bbs_postfield pf JOIN bbs_post p ON p.pid = pf.pid SET pf.content_html = ?, pf.content_text = ? WHERE p.tid = ? AND p.position = 1", htmlStr, stripTags(htmlStr), tid); err != nil {
			RET.Fail(c, 500, nil, "保存失败")
			return
		}
	}
	thread := forummodel.Api_find_thread(tid)
	field := forummodel.Api_field(tid)
	if thread != nil {
		titleForIndex, _ := thread["title"].(string)
		contentForIndex := ""
		if field != nil {
			contentForIndex, _ = field["content_text"].(string)
		}
		forummodel.IndexThread(tid, titleForIndex, contentForIndex)
	}
	forummodel.InvalidateThread(tid)
	forummodel.ScheduleDashboardRefresh()
	RET.Success(c, 0, map[string]interface{}{"tid": tid}, "已保存")
}

func requireModerator(c *gin.Context, tid int64) bool {
	uid, err := strconv.ParseInt(c.GetHeader("uid"), 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return false
	}
	thread := forummodel.Api_find_thread(tid)
	if thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return false
	}
	fid := toInt(thread["fid"])
	if !forummodel.CanModerateForum(uid, fid) {
		RET.Fail(c, 403, nil, "没有版块管理权限")
		return false
	}
	return true
}

// stick 置顶（版主/管理员权限）
func stick(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if !requireModerator(c, tid) {
		return
	}
	l, e := strconv.Atoi(c.PostForm("level"))
	if e != nil || l < 0 || l > 3 {
		RET.Fail(c, 400, nil, "level 参数错误")
		return
	}
	if forummodel.Api_set_displayorder(tid, l) {
		forummodel.InvalidateThread(tid)
		forummodel.ScheduleDashboardRefresh()
		RET.Success(c, 0, nil, "已更新置顶")
	} else {
		RET.Fail(c, 500, nil, "操作失败")
	}
}

// digest 精华
func digest(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if !requireModerator(c, tid) {
		return
	}
	l, e := strconv.Atoi(c.PostForm("level"))
	if e != nil || l < 0 || l > 3 {
		RET.Fail(c, 400, nil, "level 参数错误")
		return
	}
	if forummodel.Api_set_digest(tid, l) {
		forummodel.InvalidateThread(tid)
		forummodel.ScheduleDashboardRefresh()
		RET.Success(c, 0, nil, "已更新精华")
	} else {
		RET.Fail(c, 500, nil, "操作失败")
	}
}

// setThreadIcon 设置帖子图标（版主/管理员权限；空字符串恢复自动图标）。
func setThreadIcon(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if !requireModerator(c, tid) {
		return
	}
	icon := strings.TrimSpace(c.PostForm("icon"))
	if !forummodel.IsValidThreadIcon(icon) {
		RET.Fail(c, 400, nil, "图标参数错误")
		return
	}
	if !forummodel.SetThreadIcon(tid, icon) {
		RET.Fail(c, 500, nil, "图标保存失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"tid": tid, "icon": icon}, "图标已更新")
}

// remove 删帖（软删：displayorder 置 -1 仅版主可见，v1 简化为隐藏标记）
func remove(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if !requireModerator(c, tid) {
		return
	}
	if forummodel.Api_set_displayorder(tid, -1) {
		forummodel.InvalidateThread(tid)
		forummodel.ScheduleDashboardRefresh()
		RET.Success(c, 0, nil, "已删除")
	} else {
		RET.Fail(c, 500, nil, "操作失败")
	}
}

func toInt(v interface{}) int64 {
	n, _ := strconv.ParseInt(InputToStr(v), 10, 64)
	return n
}

// InputToStr 任意输入转字符串（数字/字符串）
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
		return strings.TrimSpace(strings.Trim(strings.Trim(strings.TrimSpace(x.(string)), "\n"), ""))
	}
}

func stripTags(html string) string {
	var out []rune
	inTag := false
	for _, r := range html {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag && r != '\n' && r != ' ' && r != '\t' && r != 160 {
			out = append(out, r)
		}
	}
	return string(out)
}
