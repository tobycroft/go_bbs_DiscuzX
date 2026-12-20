package controller

import (
	"strings"
	"testing"

	forummodel "main.go/app/v1/forum/model"
)

func TestFilterAttachmentsByPosts(t *testing.T) {
	posts := []map[string]interface{}{
		{"pid": int64(1)},
		{"pid": int64(5)},
		{"pid": "bad"},
	}
	attaches := []map[string]interface{}{
		{"pid": int64(1), "name": "op-1"},
		{"pid": int64(2), "name": "other"},
		{"pid": int64(5), "name": "op-5"},
		{"pid": int64(0), "name": "no-pid"},
		{"name": "missing-pid"},
	}

	got := filterAttachmentsByPosts(attaches, posts)
	if len(got) != 2 {
		t.Fatalf("期望只保留 2 个附件，实际 %d: %v", len(got), got)
	}
	if got[0]["name"] != "op-1" || got[1]["name"] != "op-5" {
		t.Errorf("保留的附件不对: %v", got)
	}
	if len(filterAttachmentsByPosts(attaches, nil)) != 0 {
		t.Error("没有可见楼层时附件应为空")
	}
}

func TestThreadAuthorContentKeySeparateButSharedVersion(t *testing.T) {
	tid := int64(424242)
	full := forummodel.ThreadContentKey(tid, 2, 30)
	author := forummodel.ThreadAuthorContentKey(tid, 2, 30)
	if full == author {
		t.Fatal("只看楼主与完整视图不能共用同一个缓存键")
	}
	if !strings.Contains(author, ":author:") {
		t.Errorf("作者缓存键缺少区分标记: %s", author)
	}

	// 两种视图共用同一个版本号：写帖失效后两个键都要变化。
	forummodel.InvalidateThread(tid)
	fullAfter := forummodel.ThreadContentKey(tid, 2, 30)
	authorAfter := forummodel.ThreadAuthorContentKey(tid, 2, 30)
	if fullAfter == full || authorAfter == author {
		t.Errorf("失效后缓存键未变化: full %s -> %s, author %s -> %s", full, fullAfter, author, authorAfter)
	}
}
