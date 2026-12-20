package model

import (
	"log"
	"sync"
	"time"
)

// 板块计数写缓冲：collector 写主题/回复时不再在事务内 UPDATE bbs_forum 的共享计数行，
// 而是把增量累加到进程内计数器，由单个后台 goroutine 定时用原子 UPDATE 批量写回。
// 这样彻底消除同板块并发事务对计数行的「先读后写」冲突（MySQL 1020）。
//
// 适用前提：论坛为单实例部署。多实例时每个实例各自缓冲，仍会在 flush 时并发写同一行，
// 但 flush 用的是 SET posts=posts+? 原子递增（当前读，不依赖快照），不会触发 1020，
// 只是计数仍准确、只是多个实例各自 flush 互不覆盖。

const (
	forumCountFlushInterval = 2 * time.Second
	forumCountIdleFlush     = 500 * time.Millisecond
)

type forumCountDelta struct {
	posts   int64
	threads int64
}

var (
	forumCountMu      sync.Mutex
	forumCountPending = make(map[int64]*forumCountDelta)
	forumCountOnce    sync.Once
	forumCountWake    = make(chan struct{}, 1)
)

// addForumCount 累加某板块的计数增量（仅 collector 写路径调用，事务提交成功后）。
func addForumCount(fid int64, posts, threads int64) {
	if fid <= 0 || (posts == 0 && threads == 0) {
		return
	}
	forumCountMu.Lock()
	d := forumCountPending[fid]
	if d == nil {
		d = &forumCountDelta{}
		forumCountPending[fid] = d
	}
	d.posts += posts
	d.threads += threads
	forumCountMu.Unlock()

	select {
	case forumCountWake <- struct{}{}:
	default:
	}
}

// takeForumCounts 取出并清空当前所有待写增量，返回 fid -> 增量 的快照。
func takeForumCounts() map[int64]forumCountDelta {
	forumCountMu.Lock()
	defer forumCountMu.Unlock()
	if len(forumCountPending) == 0 {
		return nil
	}
	out := make(map[int64]forumCountDelta, len(forumCountPending))
	for fid, d := range forumCountPending {
		out[fid] = forumCountDelta{posts: d.posts, threads: d.threads}
	}
	forumCountPending = make(map[int64]*forumCountDelta)
	return out
}

// restoreForumCounts 把写回失败的增量放回缓冲，等待下一轮重试，避免计数丢失。
func restoreForumCounts(batch map[int64]forumCountDelta) {
	forumCountMu.Lock()
	defer forumCountMu.Unlock()
	for fid, d := range batch {
		cur := forumCountPending[fid]
		if cur == nil {
			cur = &forumCountDelta{}
			forumCountPending[fid] = cur
		}
		cur.posts += d.posts
		cur.threads += d.threads
	}
}

// flushForumCounts 把缓冲增量写回 bbs_forum。原子递增，兼容正常发帖路径的并发计数。
func flushForumCounts() {
	batch := takeForumCounts()
	if len(batch) == 0 {
		return
	}
	db, err := collectorExecDB()
	if err != nil {
		restoreForumCounts(batch)
		log.Printf("[板块计数] 写回失败(取连接): %v", err)
		return
	}
	tx, err := db.Begin()
	if err != nil {
		restoreForumCounts(batch)
		log.Printf("[板块计数] 写回失败(开事务): %v", err)
		return
	}
	for fid, d := range batch {
		if _, err = tx.Exec("UPDATE "+forumTable+" SET posts = posts + ?, threads = threads + ? WHERE fid = ?", d.posts, d.threads, fid); err != nil {
			_ = tx.Rollback()
			restoreForumCounts(batch)
			log.Printf("[板块计数] 写回失败(fid=%d): %v", fid, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		restoreForumCounts(batch)
		log.Printf("[板块计数] 写回失败(提交): %v", err)
	}
}

// StartForumCountFlusher 启动后台写回 goroutine（全局只启动一次）。
// 有增量时快速写回（idle 窗口），否则按固定间隔兜底检查。
func StartForumCountFlusher() {
	forumCountOnce.Do(func() {
		go func() {
			defer func() { _ = recover() }()
			ticker := time.NewTicker(forumCountFlushInterval)
			defer ticker.Stop()
			for {
				select {
				case <-forumCountWake:
					time.Sleep(forumCountIdleFlush)
					flushForumCounts()
				case <-ticker.C:
					flushForumCounts()
				}
			}
		}()
	})
}

// flushForumCountsForTest 供单测直接触发写回，避免测试依赖后台 goroutine 时序。
func flushForumCountsForTest() {
	flushForumCounts()
}
