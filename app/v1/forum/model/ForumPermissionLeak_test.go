package model

import (
	"fmt"
	"testing"

	"main.go/extend/Cache"
)

// testPermissionViewer 构造不依赖 DB/Redis 的权限视图，用于验证读路径过滤逻辑。
func testPermissionViewer(uid, level int64, scopeByFid, viewLevelByFid map[int64]int) *Viewer {
	kv := map[string]string{}
	for fid, scope := range scopeByFid {
		kv[fmt.Sprintf(viewScopeKey, fid)] = fmt.Sprint(scope)
	}
	for fid, view := range viewLevelByFid {
		kv[fmt.Sprintf(viewLevelKey, fid)] = fmt.Sprint(view)
	}
	return &Viewer{UID: uid, kv: kv, level: level, levelLoaded: true}
}

func TestFilterDashboardRowsByViewScope(t *testing.T) {
	rows := []map[string]interface{}{
		{"tid": 1, "fid": 10, "title": "公开帖"},
		{"tid": 2, "fid": 42, "title": "仅登录可见"},
		{"tid": 3, "fid": 43, "title": "LV1+ 可见"},
	}
	scopes := map[int64]int{42: 1, 43: 2}

	guest := FilterDashboardRows(testPermissionViewer(0, 0, scopes, nil), rows)
	if len(guest) != 1 || guest[0]["fid"] != 10 {
		t.Fatalf("guest dashboard rows = %#v, want only fid=10", guest)
	}
	member := FilterDashboardRows(testPermissionViewer(7, 1, scopes, nil), rows)
	if len(member) != 3 {
		t.Fatalf("member dashboard rows = %#v, want all 3", member)
	}
	// 过滤不能修改原始共享缓存切片
	if len(rows) != 3 {
		t.Fatalf("source rows mutated: %#v", rows)
	}
}

func TestFilterDashboardRowsByViewLevel(t *testing.T) {
	rows := []map[string]interface{}{
		{"tid": 9, "fid": 50, "title": "高等级版块"},
	}
	levels := map[int64]int{50: 3}
	low := FilterDashboardRows(testPermissionViewer(7, 2, nil, levels), rows)
	if len(low) != 0 {
		t.Fatalf("low-level user saw restricted row: %#v", low)
	}
	high := FilterDashboardRows(testPermissionViewer(7, 3, nil, levels), rows)
	if len(high) != 1 {
		t.Fatalf("high-level user rows = %#v, want 1", high)
	}
}

func TestFilterForumLatestPostsByViewScope(t *testing.T) {
	posts := map[string]ForumLatestPost{
		"10":  {TID: 1, FID: 10, Title: "公开帖"},
		"42":  {TID: 2, FID: 42, Title: "仅登录可见"},
		"386": {TID: 3, FID: 418, Title: "公开子帖冒泡到受限父版块"},
		"12":  {TID: 4, FID: 42, Title: "受限子帖冒泡到公开父版块"},
	}
	scopes := map[int64]int{42: 1, 386: 1}
	guest := FilterForumLatestPosts(testPermissionViewer(0, 0, scopes, nil), posts)
	if len(guest) != 1 || guest["10"].Title != "公开帖" {
		t.Fatalf("guest latest posts = %#v, want only fid=10", guest)
	}
	member := FilterForumLatestPosts(testPermissionViewer(7, 1, scopes, nil), posts)
	if len(member) != 4 {
		t.Fatalf("member latest posts = %#v, want 4", member)
	}
	if len(posts) != 4 {
		t.Fatalf("source map mutated: %#v", posts)
	}
}

// TestSpiderCacheIgnoresClientViewScope 确保客户端板块权限只作用于客户端读路径，
// 不影响 Spider 缓存的收录与输出，避免 SEO 收录范围因后台权限设置而波动。
func TestSpiderCacheIgnoresClientViewScope(t *testing.T) {
	if Cache.Enabled() {
		t.Skip("skip local cache test when Redis is enabled")
	}
	const tid int64 = 910001
	Cache.SetJSON(spiderThreadKey(tid), &SpiderThreadData{Tid: tid, Fid: 42, Title: "受限板块主题"}, spiderThreadTTL)
	Cache.SetJSON(spiderHomeKey, []SpiderForumItem{{Fid: 42, Name: "客户端受限版块"}}, spiderListTTL)
	defer Cache.Del(spiderThreadKey(tid))
	defer Cache.Del(spiderHomeKey)

	got := LoadSpiderThread(tid)
	if got == nil || got.Fid != 42 {
		t.Fatalf("spider thread should ignore client view_scope, got %#v", got)
	}
	home := LoadSpiderHome()
	if len(home) != 1 || home[0].Fid != 42 {
		t.Fatalf("spider home should ignore client view_scope, got %#v", home)
	}

	// 客户端看板仍必须按权限过滤
	rows := []map[string]interface{}{{"tid": tid, "fid": 42, "title": "受限板块主题"}}
	guest := FilterDashboardRows(testPermissionViewer(0, 0, map[int64]int{42: 1}, nil), rows)
	if len(guest) != 0 {
		t.Fatalf("guest dashboard must stay filtered: %#v", guest)
	}
}
