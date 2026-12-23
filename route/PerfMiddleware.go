package route

import (
	"strconv"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"main.go/common/BaseModel/PerfModel"
)

// PerfMiddleware 在每个 /v1 请求的响应头写入本次请求的处理时间与 SQL 执行时间（单位：秒）。
// 由于 RET 会直接写出响应体、header 一旦写出便不可更改，这里包装 ResponseWriter，
// 在首次写出前（业务逻辑已完成）注入计时头。
//
// SQL 耗时使用 PerfModel 为当前 goroutine 注册的独立计数器，
// 不再取全局累计差值，避免并发请求与后台定时刷新互相污染统计。
func PerfMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		counter := PerfModel.BeginRequest()
		defer PerfModel.EndRequest()
		c.Writer = &perfWriter{
			ResponseWriter: c.Writer,
			start:          time.Now(),
			sqlNanos:       counter,
		}
		c.Next()
	}
}

type perfWriter struct {
	gin.ResponseWriter
	start    time.Time
	sqlNanos *atomic.Uint64
	injected bool
}

func (w *perfWriter) inject() {
	if w.injected {
		return
	}
	w.injected = true
	processSec := time.Since(w.start).Seconds()
	sqlSec := float64(w.sqlNanos.Load()) / float64(time.Second)
	// SQL 耗时属于处理时间的一部分，异常情况下不应超过接口整体处理时间。
	if sqlSec > processSec {
		sqlSec = processSec
	}
	if sqlSec < 0 {
		sqlSec = 0
	}
	w.Header().Set("X-Process-Time", strconv.FormatFloat(processSec, 'f', 6, 64))
	w.Header().Set("X-SQL-Time", strconv.FormatFloat(sqlSec, 'f', 6, 64))
}

func (w *perfWriter) WriteHeader(code int) {
	w.inject()
	w.ResponseWriter.WriteHeader(code)
}

func (w *perfWriter) WriteHeaderNow() {
	w.inject()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *perfWriter) Write(b []byte) (int, error) {
	w.inject()
	return w.ResponseWriter.Write(b)
}

func (w *perfWriter) WriteString(s string) (int, error) {
	w.inject()
	return w.ResponseWriter.WriteString(s)
}
