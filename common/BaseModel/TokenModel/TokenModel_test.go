package TokenModel

import (
	"testing"
	"time"

	"main.go/config/app_conf"
)

func TestIsTokenExpired(t *testing.T) {
	now := time.Now().Unix()
	ttl := int64(app_conf.TokenTTL / time.Second)
	cases := []struct {
		name     string
		issuedAt int64
		expired  bool
	}{
		{"zero", 0, true},
		{"negative", -1, true},
		{"fresh", now, false},
		{"within ttl", now - ttl + 60, false},
		{"past ttl", now - ttl - 60, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTokenExpired(tc.issuedAt); got != tc.expired {
				t.Errorf("isTokenExpired(%d)=%v, want %v", tc.issuedAt, got, tc.expired)
			}
		})
	}
}
