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
	route.GET("/:fid", detail)
	route.GET("/:fid/threads", threads)
}

func tree(c *gin.Context) {
	RET.Success(c, 0, model.Api_tree(), nil)
}

func stats(c *gin.Context) {
	RET.Success(c, 0, model.Api_stats(), nil)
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
	RET.Success(c, 0, forum, nil)
}

// threads 版块主题列表（游标分页）
// 参数：before_lastpost / before_tid / typeid / limit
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
	typeid, _ := strconv.ParseInt(c.Query("typeid"), 10, 64)
	beforeLastpost := c.Query("before_lastpost")
	beforeTid, _ := strconv.ParseInt(c.Query("before_tid"), 10, 64)

	list := model.Api_list_by_forum(fid, beforeLastpost, beforeTid, typeid, limit+1)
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
