package model

import (
	"fmt"
	"time"

	"main.go/extend/Cache"
)

/**
 * 论坛缓存键与失效约定。
 *
 * 键全部由 Cache 统一加项目前缀；这里只维护语义化的键名，
 * 任何写操作（发帖、回复、编辑、审核、采集器写入）都必须调用对应的失效函数，
 * 让下一次读取被动重建缓存。
 */

const (
	cacheKeyStats          = "forum:stats"
	cacheKeyDashboard      = "forum:dashboard"
	cacheKeyDashThreads    = "forum:dashboard:threads"
	cacheKeyDashReplies    = "forum:dashboard:replies"
	cacheKeyDashHot        = "forum:dashboard:hot"
	cacheKeyDashImages     = "forum:dashboard:images"
	cacheThreadVersionBase = "forum:thread:ver:"
	cacheThreadContentBase = "forum:thread:content:"

	statsTTL     = 60 * time.Second
	dashboardTTL = 120 * time.Second
	imagesTTL    = 300 * time.Second
	threadTTL    = 300 * time.Second
)

// LoadCachedRows 读取列表型缓存；json 反序列化后数字是 float64，
// 调用方只做透传给前端，前端统一用 toNum 归一，无需还原 int64。
func LoadCachedRows(key string) ([]map[string]interface{}, bool) {
	var rows []map[string]interface{}
	if Cache.GetJSON(key, &rows) {
		return rows, true
	}
	return nil, false
}

// LoadCachedMap 读取对象型缓存。
func LoadCachedMap(key string) (map[string]interface{}, bool) {
	var row map[string]interface{}
	if Cache.GetJSON(key, &row) && len(row) > 0 {
		return row, true
	}
	return nil, false
}

// InvalidateStats 失效站点统计（今日/昨日/总帖/会员）。
func InvalidateStats() {
	Cache.Del(cacheKeyStats)
}

// InvalidateDashboard 失效首页看板与统计；任何影响“最新/热门/图片”的写入都要调用。
func InvalidateDashboard() {
	Cache.Del(cacheKeyStats, cacheKeyDashboard, cacheKeyDashThreads, cacheKeyDashReplies, cacheKeyDashHot, cacheKeyDashImages)
}

// InvalidateThread 失效单个主题的详情缓存。
// 用版本号而不是枚举 page/limit 组合：旧键自然过期，新键由下一次访问重建。
func InvalidateThread(tid int64) {
	if tid <= 0 {
		return
	}
	Cache.Incr(threadVersionKey(tid))
}

func threadVersionKey(tid int64) string {
	return cacheThreadVersionBase + fmt.Sprint(tid)
}

// ThreadContentKey 主题详情正文缓存键：版本号 + 分页参数，失效时只需递增版本号。
func ThreadContentKey(tid int64, page, limit int) string {
	return fmt.Sprintf("%s%d:%d:%d:%d", cacheThreadContentBase, tid, Cache.Counter(threadVersionKey(tid)), page, limit)
}

// ThreadContentTTL 主题详情正文缓存时长（AOSS 临时地址有效期 24h，5 分钟足够安全）。
const ThreadContentTTL = threadTTL
