package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	forummodel "main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/config/app_conf"
	"main.go/tuuz/RET"
)

// CollectorController 论坛端采集器批量写入接口。
func CollectorController(route *gin.RouterGroup) {
	forummodel.StartForumCountFlusher()
	route.Use(BaseController.CollectorAuth())
	route.POST("/ingest", ingest)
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
