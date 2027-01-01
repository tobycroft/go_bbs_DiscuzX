package model

import (
	"fmt"
	"testing"
)

func TestAccessDeniedReason(t *testing.T) {
	cases := []struct {
		name      string
		uid       int64
		userLevel int64
		scope     int
		viewLevel int
		want      string
	}{
		{"登录即可游客", 0, 0, 1, 1, "该版块仅登录用户可访问"},
		{"LV1+游客", 0, 0, 2, 1, "该版块需要 LV1 及以上用户才能访问"},
		{"游客可见但等级不足", 0, 0, 0, 3, "该版块需要 3 级用户才能访问"},
		{"登录后等级不足", 1, 1, 1, 3, "该版块需要 3 级用户才能访问"},
		{"游客可见默认门槛", 0, 0, 0, 1, "该版块需要 1 级用户才能访问"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := &Viewer{
				UID: tc.uid,
				kv: map[string]string{
					fmt.Sprintf(viewScopeKey, 42): fmt.Sprint(tc.scope),
					fmt.Sprintf(viewLevelKey, 42): fmt.Sprint(tc.viewLevel),
				},
				level:       tc.userLevel,
				levelLoaded: true,
			}
			message, data := v.AccessDeniedReason(42)
			if message != tc.want {
				t.Fatalf("message = %q, want %q", message, tc.want)
			}
			if data["fid"] != int64(42) || data["view_scope"] != tc.scope || data["view_level"] != tc.viewLevel {
				t.Fatalf("data mismatch: %#v", data)
			}
			if data["user_level"] != tc.userLevel || data["can_access"] != false {
				t.Fatalf("data mismatch: %#v", data)
			}
		})
	}
}
