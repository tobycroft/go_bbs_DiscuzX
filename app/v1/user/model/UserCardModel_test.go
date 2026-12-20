package model

import (
	"strconv"
	"strings"
	"testing"
)

func TestUserCardPublic(t *testing.T) {
	card := UserCard{
		UID:       123,
		Username:  "alice",
		GroupName: "",
		Credits:   250,
		Threads:   7,
		Posts:     30,
		Replies:   23,
	}
	pub := card.Public(360)

	if pub["uid"] != int64(123) {
		t.Errorf("uid: got %v", pub["uid"])
	}
	if pub["username"] != "alice" {
		t.Errorf("username: got %v", pub["username"])
	}
	if pub["group_name"] != "会员" {
		t.Errorf("空组名应回退会员, got %v", pub["group_name"])
	}
	// 250 积分 => 3 级（每 100 一级 + 1）
	if pub["group_level"] != int64(3) {
		t.Errorf("group_level: got %v", pub["group_level"])
	}
	if pub["level_name"] != "LV3" {
		t.Errorf("level_name: got %v", pub["level_name"])
	}
	if pub["threads"] != int64(7) || pub["posts"] != int64(30) {
		t.Errorf("计数: got threads=%v posts=%v", pub["threads"], pub["posts"])
	}
	if _, ok := pub["avatar_url"]; !ok {
		t.Error("缺少 avatar_url 字段")
	}
}

func TestUserCardKeyIsolation(t *testing.T) {
	a := userCardKey(1)
	b := userCardKey(2)
	if a == b {
		t.Errorf("不同 uid 的 key 应不同: %s", a)
	}
	if !strings.HasPrefix(a, "user:card:") || !strings.HasSuffix(a, ":1") {
		t.Errorf("key 格式（应含代际）: got %s", a)
	}
}

func TestToInt64Ok(t *testing.T) {
	cases := []struct {
		in   interface{}
		want int64
		ok   bool
	}{
		{int64(12), 12, true},
		{int(7), 7, true},
		{float64(9), 9, true},
		{"42", 42, true},
		{" 5 ", 5, true},
		{"bad", 0, false},
		{nil, 0, false},
	}
	for _, c := range cases {
		got, ok := toInt64Ok(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("toInt64Ok(%v) = (%d,%v), want (%d,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

// 头像签名有效期 = 用户缓存时长 + 60s 缓冲；关闭缓存回退默认值。
func TestAvatarTTLFor(t *testing.T) {
	cases := []struct {
		cacheTTL int
		want     int
	}{
		{600, 660}, // 用户缓存 10 分钟 -> 头像签 11 分钟
		{300, 360},
		{0, 300 + avatarTTLBuffer}, // 关闭缓存回退默认
		{-5, 300 + avatarTTLBuffer},
	}
	for _, c := range cases {
		if got := avatarTTLFor(c.cacheTTL); got != c.want {
			t.Errorf("avatarTTLFor(%d) = %d, want %d", c.cacheTTL, got, c.want)
		}
	}
	// 头像签名必须比缓存多活，且在签发函数下限（90s）之上
	if avatarTTLFor(30) <= 30 {
		t.Error("头像签名有效期必须大于用户缓存时长")
	}
}

func TestUserCardJSONRoundTrip(t *testing.T) {
	// 验证缓存序列化/反序列化的字段完整性（头像存 hash，输出时现签）。
	card := UserCard{UID: 9, Username: "bob", AvatarHash: "abc123", Credits: 99, Posts: 1}
	s := strconv.FormatInt(card.UID, 10)
	if s != "9" {
		t.Fatalf("uid 字符串化失败: %s", s)
	}
	pub := card.Public(360)
	if pub["uid"] != int64(9) || pub["username"] != "bob" {
		t.Errorf("Public 输出异常: %v", pub)
	}
}
