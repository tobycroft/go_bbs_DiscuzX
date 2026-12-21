package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/config/app_conf"
	"main.go/tuuz/RET"
	"strconv"
)

// CollectorController 论坛端采集器批量写入接口。
func CollectorController(route *gin.RouterGroup) {
	forummodel.StartForumCountFlusher()
	route.Use(BaseController.CollectorAuth())
	route.POST("/ingest", ingest)
	route.POST("/tid-exists", tidExists)
	route.GET("/all-tids", allTIDs)
}

func ingest(c *gin.Context) {
	if c.Request.ContentLength > int64(app_conf.MaxRequestBodySize) {
		RET.Fail(c, http.StatusRequestEntityTooLarge, nil, "请求体过大")
		return
	}
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(app_conf.MaxRequestBodySize))
	}

	var payload forummodel.CollectorIngestPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			RET.Fail(c, http.StatusRequestEntityTooLarge, nil, "请求体过大")
			return
		}
		RET.Fail(c, http.StatusBadRequest, nil, "JSON 解析失败: "+err.Error())
		return
	}

	result := forummodel.Ingest(payload)
	RET.Success(c, 0, result, nil)
}

// tidExists 批量查询哪些 tid 在论坛不存在，供采集端全量对账补漏。
// 请求体：{"tids":[1,2,3]}；响应 data：{"missing":[2]}。
func tidExists(c *gin.Context) {
	var payload struct {
		TIDs []interface{} `json:"tids"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		RET.Fail(c, http.StatusBadRequest, nil, "JSON 解析失败: "+err.Error())
		return
	}
	if len(payload.TIDs) > 1000 {
		RET.Fail(c, http.StatusBadRequest, nil, "tids 数量超过 1000")
		return
	}
	tids := make([]int64, 0, len(payload.TIDs))
	for _, raw := range payload.TIDs {
		var tid int64
		switch v := raw.(type) {
		case float64:
			tid = int64(v)
		case string:
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				continue
			}
			tid = n
		default:
			continue
		}
		if tid > 0 {
			tids = append(tids, tid)
		}
	}
	missing, err := forummodel.MissingThreadTIDs(tids)
	if err != nil {
		RET.Fail(c, 500, nil, err.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{"missing": missing}, nil)
}

// allTIDs 返回论坛全部主题 tid，供采集端一次性做全量对账（避免逐批询问的高延迟）。
func allTIDs(c *gin.Context) {
	tids, err := forummodel.AllThreadTIDs()
	if err != nil {
		RET.Fail(c, 500, nil, err.Error())
		return
	}
	c.JSON(200, gin.H{"code": 0, "data": gin.H{"tids": tids}, "echo": "成功"})
}
