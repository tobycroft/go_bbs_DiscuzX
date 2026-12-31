package model

import (
	"fmt"
	"time"

	"main.go/extend/Cache"
)

/**
 * 论坛缓存键约定。
 *
 * 键全部由 Cache 统一加项目前缀；这里只维护语义化的键名。
 * 首页看板数据（forum:dashboard:* 与 forum:stats）采用「后台定时刷新、读路径只读」模型：
 *   - DashboardRefresher 按后台配置的间隔主动查库并持久化写入（SetJSONPersist，不设过期）；
 *   - 读接口只从缓存取，未命中返回空，绝不回源查库；
 *   - 任何写操作（发帖/回复/编辑/审核/点赞/采集器写入/配置变更）调用 ScheduleDashboardRefresh，
 *     异步去抖刷新后覆盖旧值；刷新失败时旧数据继续展示，不会把首页清空。
 */

const (
	cacheKeyStats          = "forum:stats"
	cacheKeyDashMeta       = "forum:dashboard:meta"
	cacheKeyDashThreads    = "forum:dashboard:threads"
	cacheKeyDashReplies    = "forum:dashboard:replies"
	cacheKeyDashHot        = "forum:dashboard:hot"
	cacheKeyDashImages     = "forum:dashboard:images"
	cacheKeyForumTree      = "forum:tree"
	cacheThreadVersionBase = "forum:thread:ver:"
	cacheThreadContentBase = "forum:thread:content:"

	threadTTL    = 300 * time.Second
	forumTreeTTL = 300 * time.Second
)

// InvalidateForumTree 失效版块树缓存（版块增删、层级/排序、名称、moderators 变更时调用）。
// 版块等级门槛等配置存 system_param，由 SystemParamModel 自己的缓存失效覆盖，不在此处处理。
func InvalidateForumTree() {
	Cache.Del(cacheKeyForumTree)
	InvalidateSpiderLists()
}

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

// InvalidateThread 失效单个主题的详情缓存。
// 用版本号而不是枚举 page/limit 组合：旧键自然过期，新键由下一次访问重建。
func InvalidateThread(tid int64) {
	if tid <= 0 {
		return
	}
	Cache.Incr(threadVersionKey(tid))
	InvalidateSpiderThread(tid)
	InvalidateSpiderLists()
}

func threadVersionKey(tid int64) string {
	return cacheThreadVersionBase + fmt.Sprint(tid)
}

// ThreadContentKey 主题详情正文缓存键：版本号 + 分页参数，失效时只需递增版本号。
func ThreadContentKey(tid int64, page, limit int) string {
	return fmt.Sprintf("%s%d:%d:%d:%d", cacheThreadContentBase, tid, Cache.Counter(threadVersionKey(tid)), page, limit)
}

// ThreadAuthorContentKey 「只看楼主」正文缓存键：与完整楼层分开存储，
// 但共用同一个 tid 版本号，Incr 后两种视图会一起失效。
func ThreadAuthorContentKey(tid int64, page, limit int) string {
	return fmt.Sprintf("%s%d:author:%d:%d:%d", cacheThreadContentBase, tid, Cache.Counter(threadVersionKey(tid)), page, limit)
}

// ThreadContentTTL 主题详情正文缓存时长（AOSS 临时地址有效期 24h，5 分钟足够安全）。
const ThreadContentTTL = threadTTL
