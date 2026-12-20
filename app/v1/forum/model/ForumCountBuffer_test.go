package model

import "testing"

func TestForumCountBufferAccumulateAndTake(t *testing.T) {
	// 每个测试独立清空缓冲
	forumCountMu.Lock()
	forumCountPending = make(map[int64]*forumCountDelta)
	forumCountMu.Unlock()

	addForumCount(10, 3, 1)
	addForumCount(10, 2, 0)
	addForumCount(20, 5, 1)
	addForumCount(0, 9, 9)  // 非法 fid 忽略
	addForumCount(30, 0, 0) // 零增量忽略

	batch := takeForumCounts()
	if len(batch) != 2 {
		t.Fatalf("期望 2 个板块增量，实际 %d", len(batch))
	}
	if d := batch[10]; d.posts != 5 || d.threads != 1 {
		t.Errorf("fid=10 增量错误: posts=%d threads=%d，期望 5/1", d.posts, d.threads)
	}
	if d := batch[20]; d.posts != 5 || d.threads != 1 {
		t.Errorf("fid=20 增量错误: posts=%d threads=%d，期望 5/1", d.posts, d.threads)
	}
	// take 后应清空
	if again := takeForumCounts(); again != nil {
		t.Errorf("take 后缓冲应为空，实际 %v", again)
	}
}

func TestForumCountBufferRestore(t *testing.T) {
	forumCountMu.Lock()
	forumCountPending = make(map[int64]*forumCountDelta)
	forumCountMu.Unlock()

	addForumCount(7, 1, 0)
	batch := takeForumCounts()
	restoreForumCounts(batch)
	restoreForumCounts(batch) // 恢复两次应累加

	got := takeForumCounts()
	if d := got[7]; d.posts != 2 || d.threads != 0 {
		t.Errorf("还原后增量错误: posts=%d threads=%d，期望 2/0", d.posts, d.threads)
	}
}

func TestForumCountBufferConcurrentAdd(t *testing.T) {
	forumCountMu.Lock()
	forumCountPending = make(map[int64]*forumCountDelta)
	forumCountMu.Unlock()

	const n = 1000
	done := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		go func() {
			addForumCount(99, 1, 0)
			done <- struct{}{}
		}()
	}
	for i := 0; i < n; i++ {
		<-done
	}
	batch := takeForumCounts()
	if d := batch[99]; d.posts != n {
		t.Errorf("并发累加丢失: posts=%d，期望 %d", d.posts, n)
	}
}
