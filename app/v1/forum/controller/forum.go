package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/extend/Turnstile"
	"main.go/tuuz/RET"
)

func ForumController(route *gin.RouterGroup) {
	model.EnsureForumSchema()
	model.StartDashboardRefresher()
	route.GET("/tree", tree)
	route.GET("/stats", stats)
	route.GET("/site", site)
	route.GET("/dashboard", dashboard)
	route.GET("/dashboard/threads", dashboardThreads)
	route.GET("/dashboard/replies", dashboardReplies)
	route.GET("/dashboard/hot", dashboardHot)
	route.GET("/dashboard/images", dashboardImages)
	// 板块右侧最新帖：独立接口，前端预留位置异步填充，异常不影响版块树。
	route.GET("/latest-posts", latestPosts)
	// 全站新贴游标分页：移动端首页无限加载。
	route.GET("/latest-threads", latestThreads)
	route.GET("/:fid", detail)
	route.GET("/:fid/threads", threads)
}

// ForumReadController 已读游标写入（登录态）。单独分组，避免把公开读路由加上鉴权。
func ForumReadController(route *gin.RouterGroup) {
	route.Use(BaseController.LoginedController())
	route.POST("/read-all", markAllForumsRead)
	route.POST("/:fid/read", markForumRead)
}

// markAllForumsRead 把当前用户在所有版块的已读游标推到最新，清除全部新帖提示。
func markAllForumsRead(c *gin.Context) {
	model.MarkAllForumsRead(BaseController.CurrentUID(c))
	RET.Success(c, 0, nil, nil)
}

// markForumRead 把当前用户在该版块的已读版本推到最新版本。
func markForumRead(c *gin.Context) {
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil || fid <= 0 {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	model.MarkForumRead(BaseController.CurrentUID(c), fid)
	RET.Success(c, 0, nil, nil)
}

// SearchController 全文搜索（全站 + 版块内）
func SearchController(route *gin.RouterGroup) {
	model.EnsureSearchTables()
	model.StartSearchBackfill()
	route.GET("", searchAll)
	route.GET("/forum/:fid", searchForum)
}

// searchAll 全站全文搜索；fid 可选。
func searchAll(c *gin.Context) {
	if Turnstile.Reject(c, Turnstile.Verify(c, Turnstile.TokenFromRequest(c))) {
		return
	}
	keyword := c.Query("keyword")
	if len([]rune(keyword)) < 1 {
		RET.Fail(c, 400, nil, "关键词不能为空")
		return
	}
	fid, _ := strconv.ParseInt(c.Query("fid"), 10, 64)
	if fid > 0 {
		uid := BaseController.AuthUID(c)
		if _, allowed := model.ForumAccessLevel(uid, fid); !allowed {
			message, data := model.ForumAccessDeniedReason(uid, fid)
			RET.Fail(c, 403, data, message)
			return
		}
	}
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	limit := 20
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 50 {
		limit = n
	}
	list := model.FilterVisibleThreads(BaseController.AuthUID(c), model.Search(keyword, fid, beforeTid, int64(limit+1)))
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": hasMore}, nil)
}

func tree(c *gin.Context) {
	list := model.Api_tree()
	uid := BaseController.AuthUID(c)
	viewer := model.NewViewer(uid)
	versions := model.ForumNewThreadVersions()
	seen := model.ForumReadVersions(uid)
	// 游客没有已读记录、也无法清除提示，不计算未读新主题数。
	if uid <= 0 {
		versions = nil
	}
	for _, group := range list {
		if forums, ok := group["forums"].([]map[string]interface{}); ok {
			for _, forum := range forums {
				decorateForumLevel(forum, viewer, versions, seen)
			}
		}
	}
	RET.Success(c, 0, list, nil)
}

// decorateForumLevel 给版块树补充等级门槛、访问/发帖权限与「新主题数」标记；
// 真正鉴权在详情/列表接口。父容器汇总自身与全部子版块的未读新主题数。
func decorateForumLevel(forum map[string]interface{}, viewer *model.Viewer, versions, seen map[string]int64) {
	if forum == nil {
		return
	}
	fid, ok := model.ToInt64Export(forum["fid"])
	if !ok || fid <= 0 {
		return
	}
	view, post, reply := viewer.ForumLevels(fid)
	_, canAccess := viewer.CanAccess(fid)
	_, canPost := viewer.CanPost(fid)
	forum["view_scope"] = viewer.ViewScope(fid)
	forum["view_level"] = view
	forum["post_level"] = post
	forum["reply_level"] = reply
	forum["can_access"] = canAccess
	forum["can_post"] = canPost
	count := model.ForumNewThreadCount(fid, versions, seen)
	if subs, ok := forum["subforums"].([]map[string]interface{}); ok {
		for _, sub := range subs {
			decorateForumLevel(sub, viewer, versions, seen)
			if n, ok := sub["new_thread_count"].(int64); ok {
				count += n
			}
		}
	}
	forum["new_thread_count"] = count
	forum["has_new_threads"] = count > 0
}

func stats(c *gin.Context) {
	RET.Success(c, 0, model.Api_stats(), nil)
}

// site 站点公开设置（名称、Logo 与论坛开闭状态），供页头/页脚/标题展示。
func site(c *gin.Context) {
	settings := SystemParamModel.SiteSettings()
	closed := "0"
	if ForumStatus.Closed() {
		closed = "1"
	}
	settings["forum_closed"] = closed
	RET.Success(c, 0, settings, nil)
}

func dashboard(c *gin.Context) {
	viewer := model.NewViewer(BaseController.AuthUID(c))
	RET.Success(c, 0, model.Api_dashboard(viewer), nil)
}

// 看板四个独立接口：各自只执行对应查询，便于并行加载与单独缓存。
func dashboardThreads(c *gin.Context) {
	viewer := model.NewViewer(BaseController.AuthUID(c))
	RET.Success(c, 0, model.Api_dashboard_threads(viewer), nil)
}

func dashboardReplies(c *gin.Context) {
	viewer := model.NewViewer(BaseController.AuthUID(c))
	RET.Success(c, 0, model.Api_dashboard_replies(viewer), nil)
}

func dashboardHot(c *gin.Context) {
	viewer := model.NewViewer(BaseController.AuthUID(c))
	RET.Success(c, 0, model.Api_dashboard_hot(viewer), nil)
}

func dashboardImages(c *gin.Context) {
	viewer := model.NewViewer(BaseController.AuthUID(c))
	RET.Success(c, 0, model.Api_dashboard_images(viewer), nil)
}

func detail(c *gin.Context) {
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	forum := model.Api_find(fid)
	if forum == nil {
		RET.Fail(c, 404, nil, "版块不存在")
		return
	}
	uid := BaseController.AuthUID(c)
	viewer := model.NewViewer(uid)
	view, post, reply := viewer.ForumLevels(fid)
	_, allowed := viewer.CanAccess(fid)
	_, canPost := viewer.CanPost(fid)
	forum["view_scope"] = viewer.ViewScope(fid)
	forum["view_level"] = view
	forum["post_level"] = post
	forum["reply_level"] = reply
	forum["user_level"] = viewer.UserLevel()
	forum["can_access"] = allowed
	forum["can_post"] = canPost
	// 版主/管理员可指定帖子图标（前端据此展示图标选择器）。
	forum["can_moderate"] = viewer.CanModerate(fid)
	if !allowed {
		message, _ := viewer.AccessDeniedReason(fid)
		RET.Fail(c, 403, forum, message)
		return
	}
	// 游客没有已读记录、也无法清除提示，不计算未读新主题数。
	versions := model.ForumNewThreadVersions()
	if uid <= 0 {
		versions = nil
	}
	decorateForumLevel(forum, viewer, versions, model.ForumReadVersions(uid))
	forum["types"] = model.Api_types(fid)
	RET.Success(c, 0, forum, nil)
}

// threads 版块主题列表（游标分页）
// 参数：order(lastpost|views|replies|dateline) / before_<order> / before_tid / typeid / digest / limit
func threads(c *gin.Context) {
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	uid := BaseController.AuthUID(c)
	viewer := model.NewViewer(uid)
	if _, allowed := viewer.CanAccess(fid); !allowed {
		message, data := viewer.AccessDeniedReason(fid)
		RET.Fail(c, 403, data, message)
		return
	}
	limit := 20
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 50 {
		limit = n
	}
	order := c.Query("order")
	switch order {
	case "views", "replies", "dateline":
	default:
		order = "lastpost"
	}
	typeid, _ := strconv.ParseInt(c.Query("typeid"), 10, 64)
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	var cursorValue interface{}
	if order == "lastpost" {
		if s := c.Query("before_lastpost"); s != "" {
			cursorValue = s
		}
	} else if s := c.Query("before_" + order); s != "" {
		cursorValue = s
	}
	digestOnly := c.Query("digest") == "1"

	fids := []interface{}{fid}
	if kids, kidErr := model.Api_child_fids(fid); kidErr == nil {
		fids = append(fids, kids...)
	}
	rawList := model.Api_list_by_forum(fids, order, cursorValue, beforeTid, typeid, digestOnly, order, limit+1)
	// 版块级已读时间一次读出，逐帖比较最后回复/发帖时间得出已读/未读。
	readMap := model.ForumLastReadMap(uid)
	list := make([]map[string]interface{}, 0, len(rawList))
	for _, thread := range rawList {
		if !viewer.CanViewThread(thread) || !viewer.CanReadThread(thread) {
			continue
		}
		threadFid, _ := model.ToInt64Export(thread["fid"])
		thread["is_new"] = model.ThreadUnreadAfter(thread, model.ForumLastReadAtFromMap(readMap, threadFid))
		delete(thread, "_lastpost_unix")
		list = append(list, thread)
	}
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	RET.Success(c, 0, map[string]interface{}{
		"list":     list,
		"has_more": hasMore,
	}, nil)
}

// searchForum 版块内标题搜索
func searchForum(c *gin.Context) {
	if Turnstile.Reject(c, Turnstile.Verify(c, Turnstile.TokenFromRequest(c))) {
		return
	}
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	uid := BaseController.AuthUID(c)
	if _, allowed := model.ForumAccessLevel(uid, fid); !allowed {
		message, data := model.ForumAccessDeniedReason(uid, fid)
		RET.Fail(c, 403, data, message)
		return
	}
	keyword := c.Query("keyword")
	if len([]rune(keyword)) < 2 {
		RET.Fail(c, 400, nil, "关键词至少需要 2 个字符")
		return
	}
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	limit := 20
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 50 {
		limit = n
	}
	list := model.FilterVisibleThreads(BaseController.AuthUID(c), model.Search(keyword, fid, beforeTid, int64(limit+1)))
	hasMore := false
	if len(list) > limit {
		hasMore = true
		list = list[:limit]
	}
	RET.Success(c, 0, map[string]interface{}{
		"list":     list,
		"has_more": hasMore,
	}, nil)
}

// latestPosts 返回各板块最新一篇主题（key 为 fid 字符串），供前端填充板块行右侧。
// 数据来自 Redis 缓存，异常时返回空对象，不影响版块树主流程。
func latestPosts(c *gin.Context) {
	viewer := model.NewViewer(BaseController.AuthUID(c))
	RET.Success(c, 0, model.Api_forum_latest_posts(viewer), nil)
}

// latestThreads 全站新贴游标分页，供首页无限滚动加载。
func latestThreads(c *gin.Context) {
	limit := 20
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 50 {
		limit = n
	}
	cursorTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	cursorDateline := c.Query("before_dateline")
	viewer := model.NewViewer(BaseController.AuthUID(c))
	list, hasMore := model.Api_latest_threads(viewer, cursorDateline, cursorTid, limit)
	RET.Success(c, 0, map[string]interface{}{
		"list":     list,
		"has_more": hasMore,
	}, nil)
}
