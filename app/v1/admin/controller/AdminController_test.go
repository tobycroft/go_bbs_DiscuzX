package controller

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSiteSettingValuePartialUpdate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("PUT", "/v1/admin/site-settings?site_theme=classic&site_logo=from-query", strings.NewReader(""))
	c.Request.PostForm = url.Values{"site_logo": {"from-form"}}

	kv := map[string]string{
		"site_name":        "原站名",
		"site_footer":      "原页脚",
		"site_theme":       "default",
		"site_verify_meta": `<meta name="google-site-verification" content="abc" />`,
	}
	// 只提交要修改的两个字段，空字符串表示显式清空。
	body := map[string]interface{}{
		"site_footer":      "",
		"site_verify_meta": "",
	}
	cases := []struct {
		key  string
		want string
	}{
		{"site_footer", ""},
		{"site_verify_meta", ""},
		{"site_name", "原站名"},
		{"site_theme", "classic"},
		{"site_logo", "from-form"},
	}
	for _, tc := range cases {
		if got := siteSettingValue(c, body, kv, tc.key); got != tc.want {
			t.Errorf("siteSettingValue(%q) = %q, want %q", tc.key, got, tc.want)
		}
	}
}

func TestSiteSettingValueEmptySnapshot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("PUT", "/v1/admin/site-settings", nil)
	if got := siteSettingValue(c, nil, nil, "site_name"); got != "" {
		t.Errorf("空快照应返回空串，得到 %q", got)
	}
}
