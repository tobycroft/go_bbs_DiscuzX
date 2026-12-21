package model

import "testing"

func TestForumHasNewThread(t *testing.T) {
	versions := map[string]int64{"2": 3, "3": 1}
	seen := map[string]int64{"2": 2, "3": 1}

	if !ForumHasNewThread(2, versions, seen) {
		t.Fatal("版本高于已读版本时应亮新帖提示")
	}
	if ForumHasNewThread(3, versions, seen) {
		t.Fatal("版本与已读版本一致时不应亮提示")
	}
	if ForumHasNewThread(99, versions, seen) {
		t.Fatal("没有版本记录的版块默认已读")
	}
	if ForumHasNewThread(0, versions, seen) {
		t.Fatal("非法 fid 不应亮提示")
	}

	// 回复不会递增版本，把已读游标推到当前版本后提示应消失。
	seen["2"] = versions["2"]
	if ForumHasNewThread(2, versions, seen) {
		t.Fatal("标记已读后不应再亮提示")
	}
}

func TestForumNewThreadCount(t *testing.T) {
	versions := map[string]int64{"2": 5, "3": 1, "4": 2}
	seen := map[string]int64{"2": 2, "3": 1, "4": 5}

	if n := ForumNewThreadCount(2, versions, seen); n != 3 {
		t.Fatalf("未读新主题数 = %d, want 3", n)
	}
	if n := ForumNewThreadCount(3, versions, seen); n != 0 {
		t.Fatalf("版本一致时未读数 = %d, want 0", n)
	}
	if n := ForumNewThreadCount(4, versions, seen); n != 0 {
		t.Fatalf("已读游标超前时未读数 = %d, want 0", n)
	}
	if n := ForumNewThreadCount(99, versions, seen); n != 0 {
		t.Fatalf("无版本记录时未读数 = %d, want 0", n)
	}
	if n := ForumNewThreadCount(0, versions, seen); n != 0 {
		t.Fatalf("非法 fid 未读数 = %d, want 0", n)
	}
	// Redis 数据丢失：两个 hash 都为空，应视为无更新。
	if n := ForumNewThreadCount(2, nil, nil); n != 0 {
		t.Fatalf("空版本时未读数 = %d, want 0", n)
	}
	seen["2"] = versions["2"]
	if n := ForumNewThreadCount(2, versions, seen); n != 0 {
		t.Fatalf("标记已读后未读数 = %d, want 0", n)
	}
}
