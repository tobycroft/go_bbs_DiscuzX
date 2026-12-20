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
