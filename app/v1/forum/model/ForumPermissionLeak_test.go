package model

import (
	"fmt"
	"testing"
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

func TestSpiderCachePermissionRecheck(t *testing.T) {
	scopes := map[int64]int{42: 1}
	data := &SpiderThreadData{Tid: 100, Fid: 42, ContentHTML: "secret"}
	if spiderThreadAllowed(testPermissionViewer(0, 0, scopes, nil), data) {
		t.Fatal("guest must not read cached spider thread from restricted forum")
	}
	if !spiderThreadAllowed(testPermissionViewer(7, 1, scopes, nil), data) {
		t.Fatal("logged-in user should read cached spider thread")
	}
	if spiderThreadAllowed(testPermissionViewer(0, 0, scopes, nil), nil) {
		t.Fatal("nil thread data must be rejected")
	}
	if spiderThreadAllowed(testPermissionViewer(0, 0, scopes, nil), &SpiderThreadData{Tid: 100}) {
		t.Fatal("thread without fid must be rejected")
	}

	items := []SpiderForumItem{
		{Fid: 10, Name: "公开版块"},
		{Fid: 42, Name: "仅登录可见"},
	}
	guestHome := spiderHomeAllowed(testPermissionViewer(0, 0, scopes, nil), items)
	if len(guestHome) != 1 || guestHome[0].Fid != 10 {
		t.Fatalf("guest spider home = %#v, want only fid=10", guestHome)
	}
	memberHome := spiderHomeAllowed(testPermissionViewer(7, 1, scopes, nil), items)
	if len(memberHome) != 2 {
		t.Fatalf("member spider home = %#v, want 2", memberHome)
	}
}
