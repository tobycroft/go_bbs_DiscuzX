package model

import "testing"

func TestStatText(t *testing.T) {
	if got := statText(nil); got != "" {
		t.Fatalf("nil = %q, want empty", got)
	}
	if got := statText("hello"); got != "hello" {
		t.Fatalf("string = %q, want hello", got)
	}
	if got := statText([]byte("标题")); got != "标题" {
		t.Fatalf("[]byte = %q, want 标题", got)
	}
	if got := statText(12345); got != "12345" {
		t.Fatalf("int = %q, want 12345", got)
	}
}

func TestPropagateForumLatestPosts(t *testing.T) {
	posts := map[string]ForumLatestPost{
		"386": {TID: 1, FID: 386, Title: "父版老帖", Time: "2026-01-01 10:00:00"},
		"387": {TID: 2, FID: 387, Title: "子版A帖", Time: "2026-12-20 09:00:00"},
		"405": {TID: 3, FID: 405, Title: "子版B帖", Time: "2026-12-22 18:30:00"},
		"900": {TID: 4, FID: 900, Title: "纯容器父", Time: ""},
		"901": {TID: 5, FID: 901, Title: "纯容器子", Time: "2026-12-21 12:00:00"},
		"902": {TID: 6, FID: 902, Title: "纯容器孙", Time: "2026-12-22 20:00:00"},
	}
	parents := map[int64]int64{
		387: 386,
		405: 386,
		901: 900,
		902: 901,
	}
	out := propagateForumLatestPosts(posts, parents)
	if got := out["386"].TID; got != 3 {
		t.Errorf("父版应显示子版最新帖 tid=3, got %d", got)
	}
	if got := out["900"].TID; got != 6 {
		t.Errorf("纯容器父版应冒泡到孙版最新帖 tid=6, got %d", got)
	}
	if got := out["901"].TID; got != 6 {
		t.Errorf("纯容器子版应冒泡到孙版最新帖 tid=6, got %d", got)
	}
	if got := out["387"].TID; got != 2 {
		t.Errorf("子版自身应保持原最新帖 tid=2, got %d", got)
	}
	if got := out["900"].FID; got != 902 {
		t.Errorf("冒泡时保留帖子实际所属 fid=902, got %d", got)
	}
	// 父版自身比所有子版更新时，应保留父版自己的帖
	posts["386"] = ForumLatestPost{TID: 9, FID: 386, Title: "父版新帖", Time: "2026-12-22 21:00:00"}
	out = propagateForumLatestPosts(posts, parents)
	if got := out["386"].TID; got != 9 {
		t.Errorf("父版自身更新时应保留 tid=9, got %d", got)
	}
	// 父子关系成环时不应死循环
	parents[386] = 405
	_ = propagateForumLatestPosts(posts, parents)
}
