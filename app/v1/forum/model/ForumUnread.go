package model

import (
	"strconv"
	"strings"
	"time"

	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/Cache"
)

/**
 * 版块级「有新帖」提示。
 *
 * 判定单位是「新主题」而不是「新回复」：
 *   - 全局版本 forum:newthread:ver 是 hash(fid -> 递增计数)，只在真正新建主题时 +1；
 *   - 每人已读 forum:read:{uid} 是 hash(fid -> 已读版本)，进入版块后推到当前版本；
 *   - 版本高于已读版本即亮标。Redis 不可用时由 Cache 层退化为进程内副本，不影响接口。
 *
 * 首次上线没有历史版本，所有人默认已读；只有上线后新进的主题会亮标。
 */

const (
	cacheKeyForumNewThreadVersion = "forum:newthread:ver"
	forumReadKeyPrefix            = "forum:read:"
	forumLastReadKeyPrefix        = "forum:lastread:"
	// forumLastReadAllField 同一 hash 里的全局字段：一键全部已读时写入，
	// 单帖已读判定取「版块已读时间」与「全局已读时间」的较大值。
	forumLastReadAllField = "0"
)

// MarkForumNewThread 版块新建主题时递增全局版本；回复不调用，因此不会触发角标。
func MarkForumNewThread(fid int64) {
	if fid <= 0 {
		return
	}
	Cache.HashIncr(cacheKeyForumNewThreadVersion, strconv.FormatInt(fid, 10))
}

// ForumNewThreadVersions 返回各版块当前新帖版本。
func ForumNewThreadVersions() map[string]int64 {
	return Cache.HashGetAllInt(cacheKeyForumNewThreadVersion)
}

// ForumReadVersions 返回指定用户各版块的已读版本；游客一律视为已读。
func ForumReadVersions(uid int64) map[string]int64 {
	if uid <= 0 {
		return map[string]int64{}
	}
	return Cache.HashGetAllInt(forumReadKeyPrefix + strconv.FormatInt(uid, 10))
}

// MarkForumRead 把用户在该版块的已读版本推到当前版本，并记录版块最近阅读时间。
// 阅读时间用于帖子列表判定单帖已读/未读：进入版块后该版块帖子全部视为已读。
func MarkForumRead(uid, fid int64) {
	if uid <= 0 || fid <= 0 {
		return
	}
	field := strconv.FormatInt(fid, 10)
	versions := Cache.HashGetAllInt(cacheKeyForumNewThreadVersion)
	Cache.HashSetInt(forumReadKeyPrefix+strconv.FormatInt(uid, 10), field, versions[field])
	Cache.HashSetInt(forumLastReadKey(uid), field, forumNowUnix())
}

// forumNowUnix 取数据库时间戳：与列表查询里的 UNIX_TIMESTAMP(lastpost) 使用同一时区基准，
// 避免 Go 进程时区与 MySQL 会话时区不一致导致新帖判定错位。
func forumNowUnix() int64 {
	raw, err := CommonModel.RawQueryValue("SELECT UNIX_TIMESTAMP()")
	if err == nil {
		if n, ok := toInt64(raw); ok && n > 0 {
			return n
		}
	}
	return time.Now().Unix()
}

func forumLastReadKey(uid int64) string {
	return forumLastReadKeyPrefix + strconv.FormatInt(uid, 10)
}

// ForumLastReadMap 返回用户各版块最近阅读时间（Unix 秒），字段 "0" 表示「全部已读」时间。
func ForumLastReadMap(uid int64) map[string]int64 {
	if uid <= 0 {
		return map[string]int64{}
	}
	return Cache.HashGetAllInt(forumLastReadKey(uid))
}

// ForumLastReadAtFromMap 取某版块生效的已读时间（版块维度与全局维度取较大值）。
func ForumLastReadAtFromMap(readMap map[string]int64, fid int64) int64 {
	at := readMap[strconv.FormatInt(fid, 10)]
	if all := readMap[forumLastReadAllField]; all > at {
		at = all
	}
	return at
}

// ForumLastReadAt 读取用户在某版块的最近阅读时间（Unix 秒），无记录返回 0。
func ForumLastReadAt(uid, fid int64) int64 {
	if uid <= 0 || fid <= 0 {
		return 0
	}
	at := Cache.HashGetInt(forumLastReadKey(uid), strconv.FormatInt(fid, 10))
	if all := Cache.HashGetInt(forumLastReadKey(uid), forumLastReadAllField); all > at {
		at = all
	}
	return at
}

// threadTimeUnix 解析主题时间字段为 Unix 秒，兼容 string / []byte / time.Time。
func threadTimeUnix(v interface{}) int64 {
	var s string
	switch x := v.(type) {
	case time.Time:
		return x.Unix()
	case string:
		s = x
	case []byte:
		s = string(x)
	default:
		return 0
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local); err == nil {
		return t.Unix()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Unix()
	}
	return 0
}

// ThreadUnreadAfter 判断主题在给定已读时间之后是否有新动态（新主题或新回复）。
// 优先使用列表查询带出的 _lastpost_unix（数据库时区换算），缺失时再按本地时间解析兜底。
func ThreadUnreadAfter(thread map[string]interface{}, readAt int64) bool {
	if thread == nil || readAt <= 0 {
		return false
	}
	if ts, ok := toInt64(thread["_lastpost_unix"]); ok && ts > 0 {
		return ts > readAt
	}
	ts := threadTimeUnix(thread["lastpost"])
	if d := threadTimeUnix(thread["dateline"]); d > ts {
		ts = d
	}
	return ts > readAt
}

// unreadVersionUpdates 计算需要推进到最新版本的字段（只写有未读的板块，减少 Redis 写入）。
func unreadVersionUpdates(versions, seen map[string]int64) map[string]int64 {
	updates := map[string]int64{}
	for field, ver := range versions {
		if seen[field] < ver {
			updates[field] = ver
		}
	}
	return updates
}

// MarkAllForumsRead 一次性把当前用户在所有版块的已读游标推到最新状态，清除全部新帖提示。
// 之后新建主题会继续递增全局版本，未读数自然从新帖重新开始计算。
func MarkAllForumsRead(uid int64) {
	if uid <= 0 {
		return
	}
	// 先记全局已读时间，保证帖子列表的单帖已读判定也同步清除。
	Cache.HashSetInt(forumLastReadKey(uid), forumLastReadAllField, forumNowUnix())
	versions := Cache.HashGetAllInt(cacheKeyForumNewThreadVersion)
	if len(versions) == 0 {
		return
	}
	key := forumReadKeyPrefix + strconv.FormatInt(uid, 10)
	for field, ver := range unreadVersionUpdates(versions, Cache.HashGetAllInt(key)) {
		Cache.HashSetInt(key, field, ver)
	}
}

// ForumNewThreadCount 返回该版块用户未读的新主题数。
// 直接取「全局新主题版本 - 已读版本」的差，纯内存减法、零额外 Redis 命令；
// Redis 数据丢失时两个 hash 均为空，差值自然为 0（视为无更新）。
func ForumNewThreadCount(fid int64, versions, seen map[string]int64) int64 {
	if fid <= 0 {
		return 0
	}
	field := strconv.FormatInt(fid, 10)
	n := versions[field] - seen[field]
	if n < 0 {
		return 0
	}
	return n
}

// ForumHasNewThread 判断该版块是否有用户未读的新主题。
func ForumHasNewThread(fid int64, versions, seen map[string]int64) bool {
	return ForumNewThreadCount(fid, versions, seen) > 0
}
