package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"main.go/app/v1/forum/model"
	"main.go/tuuz/RET"
)

func ForumController(route *gin.RouterGroup) {
	route.GET("/tree", tree)
	route.GET("/stats", stats)
	route.GET("/dashboard", dashboard)
	route.GET("/:fid", detail)
	route.GET("/:fid/threads", threads)
}

// SearchController 版块内搜索（全站搜索待独立搜索引擎接入）
func SearchController(route *gin.RouterGroup) {
	route.GET("/forum/:fid", searchForum)
}

func tree(c *gin.Context) {
	RET.Success(c, 0, model.Api_tree(), nil)
}

func stats(c *gin.Context) {
	RET.Success(c, 0, model.Api_stats(), nil)
}

func dashboard(c *gin.Context) {
	RET.Success(c, 0, model.Api_dashboard(), nil)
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
	list := model.Api_list_by_forum(fids, order, cursorValue, beforeTid, typeid, digestOnly, order, limit+1)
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

// searchForum 版块内标题搜索
func searchForum(c *gin.Context) {
	fid, err := strconv.ParseInt(c.Param("fid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "fid 参数错误")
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
	list := model.Api_search_by_forum(fid, keyword, beforeTid, limit+1)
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
