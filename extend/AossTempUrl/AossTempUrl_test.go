package AossTempUrl

import (
	"strings"
	"testing"
)

// 头像签名缓存必须与正文图片缓存隔离：共用 key 时正文会命中头像写入的短 TTL URL，
// 导致正文图片在缓存到期前提前失效（签名有效期比缓存短）。
func TestAvatarCacheKeyIsolatedFromContent(t *testing.T) {
	bucket, hash := "stb_avatar", "abc123"
	contentKey := cacheKey(bucket, hash)
	avatarKey := avatarCacheScope + cacheKey(bucket, hash)
	if contentKey == avatarKey {
		t.Fatal("头像缓存 key 不能与正文缓存 key 相同")
	}
	if strings.HasPrefix(avatarKey, avatarCacheScope) == false {
		t.Fatalf("头像 key 应带头像命名空间: %s", avatarKey)
	}
	// 正文签发用的原始 key 不应被头像命名空间污染
	if strings.HasPrefix(contentKey, avatarCacheScope) {
		t.Fatalf("正文 key 不应带头像命名空间: %s", contentKey)
	}
}

func TestAvatarCacheKeyNormalization(t *testing.T) {
	a := avatarCacheScope + cacheKey("  STB_Avatar ", " ABC123 ")
	b := avatarCacheScope + cacheKey("stb_avatar", "abc123")
	if a != b {
		t.Errorf("bucket/hash 应归一化后再拼 key: %s vs %s", a, b)
	}
}

func TestGetAvatarWithTTLEmptyHash(t *testing.T) {
	// 空 hash 应直接返回空，不发起签发请求
	for _, h := range []string{"", "   ", "0", " 0 "} {
		if got := GetAvatarWithTTL(h, "", 360); got != "" {
			t.Errorf("空 hash %q 应返回空, got %q", h, got)
		}
	}
}

func TestNormalizeAttachDomain(t *testing.T) {
	valid := map[string]string{
		"attach.tuuz.cc":               "https://attach.tuuz.cc",
		"https://attach.tuuz.cc":       "https://attach.tuuz.cc",
		"https://attach.tuuz.cc/":      "https://attach.tuuz.cc",
		" HTTPS://Attach.Tuuz.CC ":     "https://attach.tuuz.cc",
		"http://127.0.0.1:8080":        "http://127.0.0.1:8080",
		"https://cdn.example.com:8443": "https://cdn.example.com:8443",
	}
	for raw, want := range valid {
		got, ok := NormalizeAttachDomain(raw)
		if !ok || got != want {
			t.Errorf("NormalizeAttachDomain(%q) = %q, %v; want %q, true", raw, got, ok, want)
		}
	}
	invalid := []string{"", "   ", "ftp://attach.tuuz.cc", "https://attach.tuuz.cc/file", "https://attach.tuuz.cc?a=1", "https://user@attach.tuuz.cc", "attach tuuz.cc"}
	for _, raw := range invalid {
		if got, ok := NormalizeAttachDomain(raw); ok {
			t.Errorf("NormalizeAttachDomain(%q) 应判为非法, got %q", raw, got)
		}
	}
}

func TestRewriteWithOrigin(t *testing.T) {
	raw := "https://image.tuuz.cc:433/file/abc123.jpg?sign=xyz&ttl=100"
	want := "https://attach.tuuz.cc/file/abc123.jpg?sign=xyz&ttl=100"
	if got := rewriteWithOrigin(raw, "https://attach.tuuz.cc"); got != want {
		t.Errorf("rewriteWithOrigin = %q; want %q", got, want)
	}
	if got := rewriteWithOrigin(raw, ""); got != raw {
		t.Errorf("空 origin 应原样返回, got %q", got)
	}
	if got := rewriteWithOrigin("", "https://attach.tuuz.cc"); got != "" {
		t.Errorf("空 URL 应返回空, got %q", got)
	}
}

func TestParseRawInt64(t *testing.T) {
	cases := map[string]int64{
		`1700000000`:     1700000000,
		`"1700000000"`:   1700000000,
		` 1700000000 `:   1700000000,
		`""`:             0,
		`null`:           0,
		`"not-a-number"`: 0,
	}
	for raw, want := range cases {
		if got := parseRawInt64([]byte(raw)); got != want {
			t.Errorf("parseRawInt64(%s) = %d; want %d", raw, got, want)
		}
	}
}
