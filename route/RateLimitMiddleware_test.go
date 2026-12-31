package route

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"main.go/config/app_conf"
)

func setRateLimitTestConfig(cfg rateLimitConfig) {
	rateCfgMu.Lock()
	rateCfgSnap = cfg
	rateCfgAt = time.Now()
	rateCfgMu.Unlock()
}

func newRateLimitTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RateLimitMiddleware())
	r.POST("/test", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	return r
}

func TestRateLimitBodyLimit(t *testing.T) {
	setRateLimitTestConfig(rateLimitConfig{enabled: false})
	r := newRateLimitTestRouter()
	body := bytes.Repeat([]byte("a"), app_conf.MaxRequestBodySize+1)
	req := httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超大请求体应返回 413，实际 %d", w.Code)
	}
}

func TestRateLimitByIP(t *testing.T) {
	setRateLimitTestConfig(rateLimitConfig{enabled: true, ipPerMinute: 2})
	r := newRateLimitTestRouter()
	ip := "203.0.113.77:4567"
	for i := 1; i <= 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("{}"))
		req.RemoteAddr = ip
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if i <= 2 && w.Code != http.StatusOK {
			t.Fatalf("第 %d 次请求应放行，实际 %d", i, w.Code)
		}
		if i == 3 && !strings.Contains(w.Body.String(), "429") {
			t.Fatalf("第 3 次请求应被限流，实际 %d %s", w.Code, w.Body.String())
		}
	}
}

func TestRateLimitWhitelist(t *testing.T) {
	prev := app_conf.WhitelistIPs
	app_conf.WhitelistIPs = []string{"203.0.113.0/24"}
	defer func() { app_conf.WhitelistIPs = prev }()
	setRateLimitTestConfig(rateLimitConfig{enabled: true, ipPerMinute: 1})
	r := newRateLimitTestRouter()
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("{}"))
		req.RemoteAddr = "203.0.113.88:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("白名单 IP 第 %d 次请求应放行，实际 %d", i+1, w.Code)
		}
	}
}
