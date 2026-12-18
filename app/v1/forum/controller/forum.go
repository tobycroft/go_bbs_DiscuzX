package controller

import (
	"fmt"
	"strconv"

	"github.com/gin-gonic/gin"
	"main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/ForumStatus"
	"main.go/common/BaseModel/SystemParamModel"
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
	route.GET("/:fid", detail)
	route.GET("/:fid/threads", threads)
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
	keyword := c.Query("keyword")
	if len([]rune(keyword)) < 1 {
		RET.Fail(c, 400, nil, "关键词不能为空")
		return
	}
	fid, _ := strconv.ParseInt(c.Query("fid"), 10, 64)
	if fid > 0 {
		if required, allowed := model.ForumAccessLevel(BaseController.AuthUID(c), fid); !allowed {
			RET.Fail(c, 403, map[string]interface{}{"view_level": required, "fid": fid}, fmt.Sprintf("该版块需要 %d 级用户才能访问", required))
			return
		}
	}
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)
	limit := 20
	if n, e := strconv.Atoi(c.Query("limit")); e == nil && n > 0 && n <= 50 {
		limit = n
	}
	list := model.Search(keyword, fid, beforeTid, int64(limit+1))
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	RET.Success(c, 0, map[string]interface{}{"list": list, "has_more": hasMore}, nil)
}

func tree(c *gin.Context) {
	list := model.Api_tree()
	uid := BaseController.AuthUID(c)
	for _, group := range list {
		if forums, ok := group["forums"].([]map[string]interface{}); ok {
			for _, forum := range forums {
				decorateForumLevel(forum, uid)
			}
		}
	}
	RET.Success(c, 0, list, nil)
}

// decorateForumLevel 给版块树补充等级门槛与访问/发帖权限，供前端展示锁定状态；真正鉴权在详情/列表接口。
func decorateForumLevel(forum map[string]interface{}, uid int64) {
	if forum == nil {
		return
	}
	fid, ok := model.ToInt64Export(forum["fid"])
	if !ok || fid <= 0 {
		return
	}
	view, post, reply := model.ForumLevels(fid)
	_, canAccess := model.ForumAccessLevel(uid, fid)
	_, canPost := model.ForumPostLevel(uid, fid)
	forum["view_scope"] = model.ForumViewScope(fid)
	forum["view_level"] = view
	forum["post_level"] = post
	forum["reply_level"] = reply
	forum["can_access"] = canAccess
	forum["can_post"] = canPost
	if subs, ok := forum["subforums"].([]map[string]interface{}); ok {
		for _, sub := range subs {
			decorateForumLevel(sub, uid)
		}
	}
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
	RET.Success(c, 0, model.Api_dashboard(), nil)
}

// 看板四个独立接口：各自只执行对应查询，便于并行加载与单独缓存。
func dashboardThreads(c *gin.Context) {
	RET.Success(c, 0, model.Api_dashboard_threads(), nil)
}

func dashboardReplies(c *gin.Context) {
	RET.Success(c, 0, model.Api_dashboard_replies(), nil)
}

func dashboardHot(c *gin.Context) {
	RET.Success(c, 0, model.Api_dashboard_hot(), nil)
}

func dashboardImages(c *gin.Context) {
	RET.Success(c, 0, model.Api_dashboard_images(), nil)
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
	view, post, reply := model.ForumLevels(fid)
	required, allowed := model.ForumAccessLevel(uid, fid)
	_, canPost := model.ForumPostLevel(uid, fid)
	forum["view_scope"] = model.ForumViewScope(fid)
	forum["view_level"] = view
	forum["post_level"] = post
	forum["reply_level"] = reply
	forum["user_level"] = model.UserLevel(uid)
	forum["can_access"] = allowed
	forum["can_post"] = canPost
	if !allowed {
		scope := model.ForumViewScope(fid)
		message := fmt.Sprintf("该版块需要 %d 级用户才能访问", required)
		if scope == 1 {
			message = "该版块仅登录用户可访问"
		} else if scope == 2 {
			message = "该版块需要 LV1 及以上用户才能访问"
		}
		RET.Fail(c, 403, forum, message)
		return
	}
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
	if required, allowed := model.ForumAccessLevel(BaseController.AuthUID(c), fid); !allowed {
		RET.Fail(c, 403, map[string]interface{}{"view_level": required, "fid": fid}, fmt.Sprintf("该版块需要 %d 级用户才能访问", required))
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
	uid := BaseController.AuthUID(c)
	list := make([]map[string]interface{}, 0, len(rawList))
	for _, thread := range rawList {
		if !model.CanViewThread(uid, thread) || !model.CanReadThread(uid, thread) {
			continue
		}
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
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	if required, allowed := model.ForumAccessLevel(BaseController.AuthUID(c), fid); !allowed {
		RET.Fail(c, 403, map[string]interface{}{"view_level": required, "fid": fid}, fmt.Sprintf("该版块需要 %d 级用户才能访问", required))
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
	list := model.Search(keyword, fid, beforeTid, int64(limit+1))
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
