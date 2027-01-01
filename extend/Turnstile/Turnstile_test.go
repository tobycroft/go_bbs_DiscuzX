package Turnstile

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"main.go/config/app_conf"
)

func setupMock(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	oldSecret := app_conf.TurnstileSecret
	oldURL := VerifyURL
	oldClient := HTTPClient
	app_conf.TurnstileSecret = "test-secret"
	srv := httptest.NewServer(handler)
	VerifyURL = srv.URL
	HTTPClient = srv.Client()
	cacheMu.Lock()
	verified = make(map[string]time.Time)
	cacheMu.Unlock()
	t.Cleanup(func() {
		app_conf.TurnstileSecret = oldSecret
		VerifyURL = oldURL
		HTTPClient = oldClient
		srv.Close()
		cacheMu.Lock()
		verified = make(map[string]time.Time)
		cacheMu.Unlock()
	})
}

func TestVerifyFreshAndReuse(t *testing.T) {
	calls := 0
	setupMock(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if got := r.FormValue("secret"); got != "test-secret" {
			t.Errorf("secret = %q", got)
		}
		if got := r.FormValue("response"); got != "token-a" {
			t.Errorf("response = %q", got)
		}
		if got := r.FormValue("remoteip"); got == "" {
			t.Error("remoteip should be forwarded")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": true})
	})
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.Header.Set("X-Forwarded-For", "203.0.113.9")

	if err := VerifyFresh(c, "token-a"); err != nil {
		t.Fatalf("VerifyFresh: %v", err)
	}
	// VerifyFresh 不复用缓存，会再次请求 Cloudflare。
	if err := VerifyFresh(c, "token-a"); err != nil {
		t.Fatalf("second VerifyFresh: %v", err)
	}
	if calls != 2 {
		t.Fatalf("VerifyFresh calls = %d, want 2", calls)
	}
	// Verify 允许短期复用，不再请求 Cloudflare。
	if err := Verify(c, "token-a"); err != nil {
		t.Fatalf("Verify reuse: %v", err)
	}
	if calls != 2 {
		t.Fatalf("Verify calls after reuse = %d, want 2", calls)
	}
}

func TestVerifyErrors(t *testing.T) {
	t.Run("empty token", func(t *testing.T) {
		setupMock(t, func(w http.ResponseWriter, r *http.Request) {
			t.Error("should not call siteverify for empty token")
		})
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		err := Verify(c, "  ")
		if err == nil || !strings.Contains(err.Error(), "人机验证") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing secret", func(t *testing.T) {
		setupMock(t, func(w http.ResponseWriter, r *http.Request) {
			t.Error("should not call siteverify without secret")
		})
		app_conf.TurnstileSecret = ""
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		if err := Verify(c, "token"); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("err = %v, want ErrNotConfigured", err)
		}
	})
	t.Run("timeout or duplicate", func(t *testing.T) {
		setupMock(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false, "error-codes": []string{"timeout-or-duplicate"},
			})
		})
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		err := VerifyFresh(c, "token-expired")
		if err == nil || !strings.Contains(err.Error(), "过期") {
			t.Fatalf("err = %v", err)
		}
	})
}
