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
