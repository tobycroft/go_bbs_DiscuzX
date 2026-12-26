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
