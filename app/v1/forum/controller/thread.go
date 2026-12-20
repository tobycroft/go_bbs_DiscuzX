package controller

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
	usermodel "main.go/app/v1/user/model"
	"main.go/common/BaseController"
	"main.go/extend/AossTempUrl"
	"main.go/extend/Cache"
	"main.go/tuuz/RET"
)

func ThreadController(route *gin.RouterGroup) {
	forummodel.EnsureRoleTables()
	forummodel.EnsureForumSchema()
	route.GET("/:tid/permission", threadPermission)
	route.GET("/:tid/author-posts", threadAuthorPosts)
	route.GET("/:tid", threadDetail)
}

// requestUID 复用统一鉴权：公开接口只在 uid/token 校验通过时识别登录用户。
func requestUID(c *gin.Context) int64 {
	return BaseController.AuthUID(c)
}

// threadPermission 查询当前用户对主题的操作权限（未登录返回全部 false）。
func threadPermission(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	uid := requestUID(c)
	thread := forummodel.Api_find_thread(tid)
	if thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return
	}
	fid, _ := forummodel.ToInt64Export(thread["fid"])
	view, post, reply := forummodel.ForumLevels(fid)
	_, canAccess := forummodel.ForumAccessLevel(uid, fid)
	_, canPost := forummodel.ForumReplyLevel(uid, fid)
	readLevel, _ := forummodel.ToInt64Export(thread["read_level"])
	RET.Success(c, 0, map[string]interface{}{
		"can_edit":       forummodel.CanEditThread(uid, tid),
		"can_moderate":   forummodel.IsAdminOrSuperModerator(uid) && forummodel.CanEditThread(uid, tid),
		"can_move":       forummodel.IsAdminOrSuperModerator(uid) || forummodel.IsForumModerator(uid, fid),
		"movable_forums": forummodel.MovableForumOptions(uid),
		"can_report":     uid > 0,
		"can_access":     canAccess,
		"can_post":       canPost,
		"can_read":       forummodel.CanReadThread(uid, thread),
		"view_level":     view,
		"post_level":     post,
		"reply_level":    reply,
		"read_level":     readLevel,
		"user_level":     forummodel.UserLevel(uid),
		"audit_status":   thread["audit_status"],
	}, nil)
}

// threadDetail 主题详情：主题 + 楼层（含正文、作者、附件临时地址）
func threadDetail(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	page := 1
	limit := 20
	if n, e := strconv.Atoi(c.Query("page")); e == nil && n > 0 && n <= 10000 {
		page = n
	}
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 100 {
		limit = n
	}

	thread := forummodel.Api_find_thread(tid)
	if thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return
	}
	uid := requestUID(c)
	fid, ok := forummodel.ToInt64Export(thread["fid"])
	if !ok || fid <= 0 {
		RET.Fail(c, 400, nil, "主题版块参数错误")
		return
	}
	view, post, reply := forummodel.ForumLevels(fid)
	required, allowed := forummodel.ForumAccessLevel(uid, fid)
	_, canPost := forummodel.ForumReplyLevel(uid, fid)
	if !allowed {
		RET.Fail(c, 403, map[string]interface{}{
			"tid": tid, "fid": fid, "view_level": view, "post_level": post, "reply_level": reply,
			"user_level": forummodel.UserLevel(uid), "can_access": false,
		}, fmt.Sprintf("该版块需要 %d 级用户才能访问", required))
		return
	}
	if !forummodel.CanViewThread(uid, thread) {
		RET.Fail(c, 403, map[string]interface{}{"tid": tid}, "该主题尚未通过审核或已被拒绝")
		return
	}
	if !forummodel.CanReadThread(uid, thread) {
		readLevel, _ := forummodel.ToInt64Export(thread["read_level"])
		RET.Fail(c, 403, map[string]interface{}{
			"tid": tid, "read_level": readLevel, "user_level": forummodel.UserLevel(uid),
		}, fmt.Sprintf("该主题需要 %d 级用户才能阅读", readLevel))
		return
	}

	go forummodel.Api_incr_views(tid)
	if uid > 0 {
		go usermodel.RecordHistory(uid, tid)
	}

	// 正文、楼层、附件与图片临时地址是整页最重的一段（多次查询 + AOSS 签名），
	// 按 tid + 版本号 + 分页缓存；帖内有写入时递增版本号被动重建。
	content := threadContent{}
	cacheKey := forummodel.ThreadContentKey(tid, page, limit)
	if !Cache.GetJSON(cacheKey, &content) {
		content = buildThreadContent(tid, page, limit)
		if len(content.Posts) > 0 {
			Cache.SetJSON(cacheKey, content, forummodel.ThreadContentTTL)
		}
	}

	// 主题头部字段用实时数据，只有正文走缓存，避免标题/回复数/浏览数与列表不一致。
	onlyAuthor := false
	if v, ok := forummodel.ToInt64Export(thread["only_author"]); ok && v == 1 {
		onlyAuthor = true
	}
	// 「此帖仅作者可见」：楼主与管理人员能看到全部回复，其他人只能看到自己的楼层。
	canSeeOnlyAuthor := !onlyAuthor || forummodel.CanSeeOnlyAuthorContent(uid, thread)
	postsOut, attachmentsOut := content.Posts, content.Attachments
	if onlyAuthor && !canSeeOnlyAuthor {
		postsOut, attachmentsOut = maskOnlyAuthorContent(content.Posts, content.Attachments, uid)
	}

	threadOut := map[string]interface{}{
		"tid":          thread["tid"],
		"fid":          thread["fid"],
		"typeid":       thread["typeid"],
		"type_name":    thread["type_name"],
		"title":        thread["title"],
		"author_uid":   thread["author_uid"],
		"author_name":  thread["author_name"],
		"dateline":     thread["dateline"],
		"lastpost":     thread["lastpost"],
		"replies":      thread["replies"],
		"views":        thread["views"],
		"displayorder": thread["displayorder"],
		"digest":       thread["digest"],
		"is_poll":      thread["is_poll"],
		"only_author":  onlyAuthor,
		"content_html": content.ContentHTML,
	}

	RET.Success(c, 0, map[string]interface{}{
		"thread":              threadOut,
		"posts":               postsOut,
		"attachments":         attachmentsOut,
		"total":               content.Total,
		"page":                page,
		"pageCount":           (int(content.Total) + limit - 1) / limit,
		"view_level":          view,
		"post_level":          post,
		"reply_level":         reply,
		"user_level":          forummodel.UserLevel(uid),
		"can_post":            canPost,
		"only_author_visible": canSeeOnlyAuthor,
	}, nil)
}

// threadAuthorPosts 「只看楼主」独立接口：只返回楼主（主题作者）发的楼层，
// 其他人的楼层与附件都不返回。权限校验与 threadDetail 完全一致，避免绕过限制。
func threadAuthorPosts(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	page := 1
	limit := 20
	if n, e := strconv.Atoi(c.Query("page")); e == nil && n > 0 && n <= 10000 {
		page = n
	}
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 100 {
		limit = n
	}

	thread := forummodel.Api_find_thread(tid)
	if thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return
	}
	uid := requestUID(c)
	fid, ok := forummodel.ToInt64Export(thread["fid"])
	if !ok || fid <= 0 {
		RET.Fail(c, 400, nil, "主题版块参数错误")
		return
	}
	view, post, reply := forummodel.ForumLevels(fid)
	required, allowed := forummodel.ForumAccessLevel(uid, fid)
	_, canPost := forummodel.ForumReplyLevel(uid, fid)
	if !allowed {
		RET.Fail(c, 403, map[string]interface{}{
			"tid": tid, "fid": fid, "view_level": view, "post_level": post, "reply_level": reply,
			"user_level": forummodel.UserLevel(uid), "can_access": false,
		}, fmt.Sprintf("该版块需要 %d 级用户才能访问", required))
		return
	}
	if !forummodel.CanViewThread(uid, thread) {
		RET.Fail(c, 403, map[string]interface{}{"tid": tid}, "该主题尚未通过审核或已被拒绝")
		return
	}
	if !forummodel.CanReadThread(uid, thread) {
		readLevel, _ := forummodel.ToInt64Export(thread["read_level"])
		RET.Fail(c, 403, map[string]interface{}{
			"tid": tid, "read_level": readLevel, "user_level": forummodel.UserLevel(uid),
		}, fmt.Sprintf("该主题需要 %d 级用户才能阅读", readLevel))
		return
	}

	authorUID, ok := forummodel.ToInt64Export(thread["author_uid"])
	if !ok || authorUID <= 0 {
		RET.Fail(c, 400, nil, "主题作者参数错误")
		return
	}

	// 与完整楼层视图分开缓存，但共用同一个 tid 版本号，写帖后一起失效。
	content := threadContent{}
	cacheKey := forummodel.ThreadAuthorContentKey(tid, page, limit)
	if !Cache.GetJSON(cacheKey, &content) {
		content = buildThreadContentFiltered(tid, page, limit, authorUID)
		if len(content.Posts) > 0 {
			Cache.SetJSON(cacheKey, content, forummodel.ThreadContentTTL)
		}
	}

	onlyAuthor := false
	if v, ok := forummodel.ToInt64Export(thread["only_author"]); ok && v == 1 {
		onlyAuthor = true
	}
	// 「此帖仅作者可见」时，楼主自己的楼层本来就对所有读者可见，这里无需再裁剪。
	canSeeOnlyAuthor := !onlyAuthor || forummodel.CanSeeOnlyAuthorContent(uid, thread)

	threadOut := map[string]interface{}{
		"tid":          thread["tid"],
		"fid":          thread["fid"],
		"typeid":       thread["typeid"],
		"type_name":    thread["type_name"],
		"title":        thread["title"],
		"author_uid":   thread["author_uid"],
		"author_name":  thread["author_name"],
		"dateline":     thread["dateline"],
		"lastpost":     thread["lastpost"],
		"replies":      thread["replies"],
		"views":        thread["views"],
		"displayorder": thread["displayorder"],
		"digest":       thread["digest"],
		"is_poll":      thread["is_poll"],
		"only_author":  onlyAuthor,
		"content_html": content.ContentHTML,
	}

	RET.Success(c, 0, map[string]interface{}{
		"thread":              threadOut,
		"posts":               content.Posts,
		"attachments":         content.Attachments,
		"total":               content.Total,
		"page":                page,
		"pageCount":           (int(content.Total) + limit - 1) / limit,
		"view_level":          view,
		"post_level":          post,
		"reply_level":         reply,
		"user_level":          forummodel.UserLevel(uid),
		"can_post":            canPost,
		"only_author_visible": canSeeOnlyAuthor,
		"author_only":         true,
	}, nil)
}

// maskOnlyAuthorContent 按查看者裁剪「此帖仅作者可见」主题的楼层与附件：
// 查看者自己的楼层（含首帖）保留，其余楼层正文清空并标记 hidden，对应附件一并移除。
func maskOnlyAuthorContent(posts []map[string]interface{}, attaches []map[string]interface{}, uid int64) ([]map[string]interface{}, []map[string]interface{}) {
	visible := make(map[int64]bool, len(posts))
	out := make([]map[string]interface{}, 0, len(posts))
	for _, p := range posts {
		author, _ := forummodel.ToInt64Export(p["author_uid"])
		pid, _ := forummodel.ToInt64Export(p["pid"])
		position, _ := forummodel.ToInt64Export(p["position"])
		if position <= 1 || (uid > 0 && author == uid) {
			visible[pid] = true
			out = append(out, p)
			continue
		}
		masked := make(map[string]interface{}, len(p))
		for k, v := range p {
			masked[k] = v
		}
		masked["content_html"] = ""
		masked["hidden"] = true
		out = append(out, masked)
	}
	kept := make([]map[string]interface{}, 0, len(attaches))
	for _, a := range attaches {
		pid, _ := forummodel.ToInt64Export(a["pid"])
		if visible[pid] {
			kept = append(kept, a)
		}
	}
	return out, kept
}

// threadContent 主题详情里可缓存的部分（不含任何随用户权限变化的数据）。
type threadContent struct {
	ContentHTML string                   `json:"content_html"`
	Posts       []map[string]interface{} `json:"posts"`
	Attachments []map[string]interface{} `json:"attachments"`
	Total       int64                    `json:"total"`
}

// buildThreadContent 组装主题正文、当前页楼层、附件，并把 AOSS 引用批量签成临时地址。
func buildThreadContent(tid int64, page, limit int) threadContent {
	return buildThreadContentFiltered(tid, page, limit, 0)
}

// buildThreadContentFiltered authorUID > 0 时只取该作者的楼层（只看楼主），
// 同时把附件收敛到可见楼层，避免泄露其他人的附件。
func buildThreadContentFiltered(tid int64, page, limit int, authorUID int64) threadContent {
	total := forummodel.Api_post_count(tid)
	posts := forummodel.Api_posts(tid, page, limit)
	if authorUID > 0 {
		total = forummodel.Api_post_count_by_author(tid, authorUID)
		posts = forummodel.Api_posts_by_author(tid, authorUID, page, limit)
	}

	// 楼层正文
	pids := make([]interface{}, 0, len(posts))
	for _, p := range posts {
		pids = append(pids, p["pid"])
	}
	fields := forummodel.Api_post_fields(pids)

	// 作者信息改为前端按 uid 异步调 /user/cards/:uids 补全（独立缓存、可配 TTL）。
	// 帖子接口只带 uid + 冗余 author_name 供首屏显示，不再逐楼层查 member/profile。

	// 整帖图片一次性批量签发：主题正文 + 当前页所有楼层正文 + 附件，
	// 只发一次（或按 100 张分批）AOSS 请求，避免逐张图片串行签发。
	tf := forummodel.Api_field(tid)
	refs := []AossTempUrl.Ref{}
	if tf != nil {
		refs = append(refs, AossTempUrl.RefsInHTML(InputToStr(tf["content_html"]))...)
	}
	for _, f := range fields {
		if f != nil {
			refs = append(refs, AossTempUrl.RefsInHTML(InputToStr(f["content_html"]))...)
		}
	}
	attaches := forummodel.Api_attachments(tid)
	if authorUID > 0 {
		attaches = filterAttachmentsByPosts(attaches, posts)
	}
	for _, a := range attaches {
		h, _ := a["aoss_md5"].(string)
		bucket, _ := a["aoss_bucket"].(string)
		refs = append(refs, AossTempUrl.Ref{Bucket: bucket, Hash: h})
	}
	signer := AossTempUrl.SignerFor(AossTempUrl.SignMany(refs))

	// 附件 → 批量签好的临时地址
	attachList := make([]map[string]interface{}, 0, len(attaches))
	for _, a := range attaches {
		h, _ := a["aoss_md5"].(string)
		bucket, _ := a["aoss_bucket"].(string)
		attachList = append(attachList, map[string]interface{}{
			"id":          a["id"],
			"pid":         a["pid"],
			"name":        a["name"],
			"url":         signer(bucket, h),
			"md5":         h,
			"bucket":      bucket,
			"image_count": 0,
		})
	}
	// 正文里的 AOSS 引用替换为批量签好的临时地址
	rewriter := func(html interface{}) interface{} {
		s, _ := html.(string)
		if s == "" {
			return s
		}
		return AossTempUrl.RewriteHtmlWith(s, signer)
	}

	postList := make([]map[string]interface{}, 0, len(posts))
	for _, p := range posts {
		pid, _ := forummodel.ToInt64Export(p["pid"])
		f := fields[pid]
		item := map[string]interface{}{
			"pid":         p["pid"],
			"tid":         p["tid"],
			"position":    p["position"],
			"author_uid":  p["author_uid"],
			"author_name": p["author_name"],
			"dateline":    p["dateline"],
			"subject":     p["subject"],
			"quote_pid":   p["quote_pid"],
			"image_count": p["image_count"],
			"content_html": rewriter(func() interface{} {
				if f != nil {
					return f["content_html"]
				}
				return ""
			}()),
		}
		// 只带 uid 与冗余用户名供首屏渲染；头像/组/积分/等级/计数由前端调
		// /user/cards/:uids 异步补全，作者数据因此可独立缓存并配置 TTL。
		item["author"] = map[string]interface{}{
			"uid":      p["author_uid"],
			"username": p["author_name"],
		}
		postList = append(postList, item)
	}

	// 主题正文：只缓存签好临时地址后的 HTML，主题头部字段由调用方按实时数据填充。
	contentHTML := ""
	if tf != nil {
		contentHTML, _ = rewriter(tf["content_html"]).(string)
	}
	return threadContent{ContentHTML: contentHTML, Posts: postList, Attachments: attachList, Total: total}
}

// filterAttachmentsByPosts 只保留挂在可见楼层上的附件；pid 缺失或为 0 的附件一律丢弃。
func filterAttachmentsByPosts(attaches, posts []map[string]interface{}) []map[string]interface{} {
	visible := make(map[int64]bool, len(posts))
	for _, p := range posts {
		pid, _ := forummodel.ToInt64Export(p["pid"])
		if pid > 0 {
			visible[pid] = true
		}
	}
	out := make([]map[string]interface{}, 0, len(attaches))
	for _, a := range attaches {
		pid, _ := forummodel.ToInt64Export(a["pid"])
		if visible[pid] {
			out = append(out, a)
		}
	}
	return out
}
