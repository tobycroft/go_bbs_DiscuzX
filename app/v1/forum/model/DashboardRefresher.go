package model

import (
	"sync"
	"time"

	"main.go/common/BaseModel/SystemParamModel"
	"main.go/extend/Cache"
)

// refreshDebounce 写操作触发刷新的去抖窗口：短时间内连续写入只合并成一次刷新，
// 避免发帖风暴时反复查库。期间旧缓存继续对外服务。
const refreshDebounce = 2 * time.Second

var (
	refreshOnce      sync.Once
	refreshMu        sync.Mutex
	refreshScheduled bool
	lastRefreshAt    int64
	lastRefreshOK    bool
)

// RefreshDashboard 同步重建首页看板与统计，并持久化覆盖写入 Redis（不设过期）。
// 单项查询失败时跳过该项写入、保留旧值，避免短暂抖动把首页清空。
func RefreshDashboard() {
	refreshMu.Lock()
	defer refreshMu.Unlock()
	doRefresh()
}

func doRefresh() {
	defer func() {
		_ = recover()
	}()

	stats := buildStats()
	Cache.SetJSONPersist(cacheKeyStats, stats)

	if rows, err := buildDashboardThreads(); err == nil {
		Cache.SetJSONPersist(cacheKeyDashThreads, rows)
	}
	if rows, err := buildDashboardReplies(); err == nil {
		Cache.SetJSONPersist(cacheKeyDashReplies, rows)
	}
	if rows, err := buildDashboardHot(); err == nil {
		Cache.SetJSONPersist(cacheKeyDashHot, rows)
	}
	// 图片：AOSS 抖动会签不到地址，本次为空就保留上一份，不覆盖。
	if rows, err := buildDashboardImages(); err == nil && len(rows) > 0 {
		Cache.SetJSONPersist(cacheKeyDashImages, rows)
	}
	// 板块右侧最新帖：与看板共用定时刷新与写操作去抖刷新，读接口只走 Redis。
	RefreshForumLatestPosts()

	now := time.Now().Unix()
	Cache.SetJSONPersist(cacheKeyDashMeta, map[string]interface{}{
		"updated_at": now,
		"interval":   SystemParamModel.DashboardRefreshInterval(),
	})
	lastRefreshAt = now
	lastRefreshOK = true
}

// ScheduleDashboardRefresh 异步、去抖地触发一次刷新。
// 所有影响看板的写操作（发帖/回复/编辑/审核/点赞/采集器写入/配置变更）都调用它：
// 不阻塞请求、不主动失效旧缓存，刷新完成后原子覆盖，旧数据在此期间照常展示。
func ScheduleDashboardRefresh() {
	refreshMu.Lock()
	if refreshScheduled {
		refreshMu.Unlock()
		return
	}
	refreshScheduled = true
	refreshMu.Unlock()
	go func() {
		defer func() { _ = recover() }()
		time.Sleep(refreshDebounce)
		refreshMu.Lock()
		refreshScheduled = false
		refreshMu.Unlock()
		RefreshDashboard()
	}()
}

// StartDashboardRefresher 启动后台定时刷新 goroutine（全局只启动一次）：
// 启动后立即刷新一次，之后按后台配置的间隔循环；配置变更会在下一轮生效。
func StartDashboardRefresher() {
	refreshOnce.Do(func() {
		go func() {
			for {
				func() {
					defer func() { _ = recover() }()
					RefreshDashboard()
				}()
				time.Sleep(time.Duration(SystemParamModel.DashboardRefreshInterval()) * time.Second)
			}
		}()
	})
}

// DashboardRefreshStatus 后台看板刷新状态：当前间隔、上次刷新时间与是否成功、距下次刷新秒数。
func DashboardRefreshStatus() map[string]interface{} {
	interval := SystemParamModel.DashboardRefreshInterval()
	now := time.Now().Unix()
	nextIn := int64(0)
	if lastRefreshAt > 0 {
		nextIn = lastRefreshAt + int64(interval) - now
		if nextIn < 0 {
			nextIn = 0
		}
	}
	return map[string]interface{}{
		"interval":        interval,
		"last_refresh_at": lastRefreshAt,
		"last_refresh_ok": lastRefreshOK,
		"next_refresh_in": nextIn,
		"server_now":      now,
	}
}
