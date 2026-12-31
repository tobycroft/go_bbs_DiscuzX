package SystemParamModel

import "testing"

func TestEnabledFlag(t *testing.T) {
	// 未配置必须视为开启，保证旧部署升级后注册/登录不会被意外关掉。
	for _, raw := range []string{"", "1", "true", "TRUE", "yes", "on"} {
		if !EnabledFlag(raw) {
			t.Fatalf("EnabledFlag(%q) 应为 true", raw)
		}
	}
	for _, raw := range []string{"0", "false", "no", "off", "garbage"} {
		if EnabledFlag(raw) {
			t.Fatalf("EnabledFlag(%q) 应为 false", raw)
		}
	}
	if EnabledValue(true) != "1" || EnabledValue(false) != "0" {
		t.Fatal("EnabledValue 应归一为 1/0")
	}
}

func TestNormalizeVerifyMeta(t *testing.T) {
	if got, ok := NormalizeVerifyMeta("   "); !ok || got != "" {
		t.Fatalf("空输入应清空，got=%q ok=%v", got, ok)
	}

	// 支持直接粘贴 Google 验证标签，保留 name/content。
	got, ok := NormalizeVerifyMeta(`<meta name="google-site-verification" content="3O-i_yHqOcm9KIO8VHwt38JrfrZ_Ic04-0_g0bm6nwY" />`)
	want := `<meta name="google-site-verification" content="3O-i_yHqOcm9KIO8VHwt38JrfrZ_Ic04-0_g0bm6nwY" />`
	if !ok || got != want {
		t.Fatalf("Google 验证标签归一失败，got=%q ok=%v", got, ok)
	}

	// 兼容粘贴整段说明文字、属性顺序颠倒、单引号与多余属性，只保留 name/content。
	raw := `1. 复制下面的元标记，并将其粘贴至您网站的首页中。
<meta content='abc&amp;def' data-x="1" name='msvalidate.01'>
<meta name="baidu-site-verification" content="code123" />`
	got, ok = NormalizeVerifyMeta(raw)
	want = "<meta name=\"msvalidate.01\" content=\"abc&amp;def\" />\n<meta name=\"baidu-site-verification\" content=\"code123\" />"
	if !ok || got != want {
		t.Fatalf("多条验证标签归一失败，got=%q ok=%v", got, ok)
	}

	// 同名标签去重，保留最后一条。
	got, ok = NormalizeVerifyMeta(`<meta name="google-site-verification" content="old"><meta name="google-site-verification" content="new">`)
	if !ok || got != `<meta name="google-site-verification" content="new" />` {
		t.Fatalf("同名标签应去重，got=%q ok=%v", got, ok)
	}

	// 非法输入拒绝：无 meta、缺少 content、name 含非法字符。
	for _, bad := range []string{
		`google-site-verification=xxx`,
		`<meta name="google-site-verification" />`,
		`<meta name="bad name" content="x" />`,
		"<meta name=\"google-site-verification\" content=\"a\x00b\" />",
	} {
		if _, ok := NormalizeVerifyMeta(bad); ok {
			t.Fatalf("非法输入 %q 应被拒绝", bad)
		}
	}
}

func TestNormalizeSEOSettings(t *testing.T) {
	if got, ok := NormalizeSiteURL("  HTTPS://StBoy.Tuuz.Fun/  "); !ok || got != "https://stboy.tuuz.fun" {
		t.Fatalf("NormalizeSiteURL = (%q,%v)", got, ok)
	}
	if got, ok := NormalizeSiteURL(""); !ok || got != "" {
		t.Fatalf("空站点地址应允许并按请求域名推导，got=(%q,%v)", got, ok)
	}
	for _, bad := range []string{"ftp://a.com", "https://a.com/thread/1", "https://a.com/?x=1", "javascript:alert(1)", "//a.com"} {
		if _, ok := NormalizeSiteURL(bad); ok {
			t.Fatalf("非法站点地址 %q 应被拒绝", bad)
		}
	}
	if got, ok := NormalizeSiteLanguage(""); !ok || got != DefaultSiteLanguage {
		t.Fatalf("空语言应回退默认，got=(%q,%v)", got, ok)
	}
	if got, ok := NormalizeSiteLanguage("en-US"); !ok || got != "en-US" {
		t.Fatalf("en-US 应通过，got=(%q,%v)", got, ok)
	}
	if _, ok := NormalizeSiteLanguage("zh CN<script>"); ok {
		t.Fatal("非法语言标签应被拒绝")
	}
	for _, want := range []string{"-", "|", "·", "_", "—"} {
		if got, ok := NormalizeTitleSeparator(want); !ok || got != want {
			t.Fatalf("分隔符 %q 应通过，got=(%q,%v)", want, got, ok)
		}
	}
	if _, ok := NormalizeTitleSeparator("<script>"); ok {
		t.Fatal("非法分隔符应被拒绝")
	}
	if got, ok := NormalizeDescSupplement(""); !ok || got != DefaultDescSupplement {
		t.Fatalf("空补充文案应回退默认，got=(%q,%v)", got, ok)
	}
	if _, ok := NormalizeSiteICP("京ICP备12345678号<script>"); ok {
		t.Fatal("含 HTML 的 ICP 应被拒绝")
	}
	if got, ok := NormalizeRobotsExtra("Disallow: /foo\n\n# comment\nAllow: /foo/bar"); !ok || got != "Disallow: /foo\n# comment\nAllow: /foo/bar" {
		t.Fatalf("robots 附加规则归一失败，got=(%q,%v)", got, ok)
	}
	for _, bad := range []string{"Sitemap: https://evil.com/s.xml", "Disallow: /<script>", "Disallow: /a\x00b"} {
		if _, ok := NormalizeRobotsExtra(bad); ok {
			t.Fatalf("非法 robots 规则 %q 应被拒绝", bad)
		}
	}
	if got, ok := NormalizeSpiderLimit("", 10, 100, 100); !ok || got != 100 {
		t.Fatalf("空上限应回退默认，got=(%d,%v)", got, ok)
	}
	if _, ok := NormalizeSpiderLimit("5", 10, 100, 100); ok {
		t.Fatal("低于范围的上限应被拒绝")
	}
}
