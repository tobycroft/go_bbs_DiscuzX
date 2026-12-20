package model

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	adminmodel "main.go/app/v1/admin/model"
	"main.go/common/BaseModel/CommonModel"
	"main.go/common/BaseModel/SystemParamModel"
	"main.go/extend/AossTempUrl"
	"main.go/extend/Cache"
)

// UserCardModel 帖子页作者卡片的原子化数据源：按 uid 独立缓存，
// 命中走 Redis（Cache 自动降级本地），未命中回源 MySQL 并写缓存。
//
// 缓存里只存原始字段（含头像 hash），头像临时地址在输出时现签。
// 头像签名 TTL 跟随用户缓存时长（+60s 缓冲）：缓存期内头像一定有效，
// 缓存失效 60s 后头像也随之失效，不用生成 24h 的长签名地址。
const (
	userCardCacheBase = "user:card:"
	userCardEpochKey  = "user:card:epoch"
)

type UserCard struct {
	UID        int64  `json:"uid"`
	Username   string `json:"username"`
	GroupName  string `json:"group_name"`
	Credits    int64  `json:"credits"`
	AvatarHash string `json:"avatar_hash"`
	AvatarURL  string `json:"avatar_url"`
	Threads    int64  `json:"threads"`
	Posts      int64  `json:"posts"`
	Replies    int64  `json:"replies"`
}

// userCardKey 带全局代际：清空全部缓存时只需递增 epoch，旧键随 TTL 自然淘汰，
// 无需 SCAN 全库（Redis 封装未提供安全的按前缀删除）。
func userCardKey(uid int64) string {
	return userCardCacheBase + strconv.FormatInt(Cache.Counter(userCardEpochKey), 10) + ":" + strconv.FormatInt(uid, 10)
}

// ClearAllUserCards 清空全部用户卡片缓存（递增代际，旧键在下一次写入后不再被读取）。
func ClearAllUserCards() {
	Cache.Incr(userCardEpochKey)
}

var (
	userTTLCache   atomic.Int64
	userTTLChecked atomic.Int64
)

// userCacheTTL 进程内缓存 TTL（60s 刷新），避免每次读卡片都先查一次 DB 配置。
func userCacheTTL() int {
	now := time.Now().Unix()
	if now-userTTLChecked.Load() >= 60 {
		userTTLCache.Store(int64(SystemParamModel.UserCacheTTL()))
		userTTLChecked.Store(now)
	}
	return int(userTTLCache.Load())
}

// RefreshUserCacheTTL 后台保存缓存时长后调用，让新配置立即生效。
func RefreshUserCacheTTL() {
	userTTLChecked.Store(0)
}

// avatarTTLBuffer 头像签名比用户缓存多活的缓冲秒数。
const avatarTTLBuffer = 60

// avatarTTLFor 头像签名有效期 = 用户缓存时长 + 缓冲。
// 关闭缓存（ttl=0）时回退默认值，避免签发极短地址。
func avatarTTLFor(cacheTTL int) int {
	if cacheTTL <= 0 {
		cacheTTL = SystemParamModel.UserCacheTTLDefault
	}
	return cacheTTL + avatarTTLBuffer
}

// InvalidateUserCard 失效单个用户卡片缓存（资料/头像/积分/等级变更时调用）。
func InvalidateUserCard(uid int64) {
	if uid > 0 {
		Cache.Del(userCardKey(uid))
	}
}

// LoadUserCards 按 uid 批量取卡片：命中缓存直接返回，未命中批量回源 MySQL 后写缓存。
// 返回 map 的 key 是 uid 字符串，与前端按 uid 回填的用法对齐。
func LoadUserCards(uids []int64) map[string]map[string]interface{} {
	out := make(map[string]map[string]interface{}, len(uids))
	if len(uids) == 0 {
		return out
	}
	ttl := userCacheTTL()
	avatarTTL := avatarTTLFor(ttl)
	missing := make([]int64, 0, len(uids))
	for _, uid := range uids {
		if uid <= 0 {
			continue
		}
		var card UserCard
		if ttl > 0 && Cache.GetJSON(userCardKey(uid), &card) {
			out[strconv.FormatInt(uid, 10)] = card.Public(avatarTTL)
		} else {
			missing = append(missing, uid)
		}
	}
	if len(missing) > 0 {
		for _, card := range loadCardsFromDB(missing) {
			out[strconv.FormatInt(card.UID, 10)] = card.Public(avatarTTL)
			if ttl > 0 {
				Cache.SetJSON(userCardKey(card.UID), card, time.Duration(ttl)*time.Second)
			}
		}
	}
	return out
}

// Public 输出给前端：头像按传入 TTL 现签临时地址，等级由积分现算，避免缓存里固化会过期的数据。
func (c UserCard) Public(avatarTTL int) map[string]interface{} {
	level := adminmodel.LevelInfo(c.Credits)
	group := c.GroupName
	if group == "" {
		group = "会员"
	}
	levelNum := toInt64(level["level"])
	return map[string]interface{}{
		"uid":            c.UID,
		"username":       c.Username,
		"group_name":     group,
		"credits":        c.Credits,
		"avatar_url":     AossTempUrl.GetAvatarWithTTL(c.AvatarHash, c.AvatarURL, avatarTTL),
		"threads":        c.Threads,
		"posts":          c.Posts,
		"replies":        c.Replies,
		"group_level":    levelNum,
		"level_name":     "LV" + strconv.FormatInt(levelNum, 10),
		"level_progress": toInt64(level["progress"]),
		"level_next":     toInt64(level["need"]),
	}
}

// loadCardsFromDB 一次批量回源：计数用 GROUP BY，会员/资料用 IN，避免 N+1 查询。
func loadCardsFromDB(uids []int64) []UserCard {
	if len(uids) == 0 {
		return nil
	}
	parts := make([]string, 0, len(uids))
	for _, uid := range uids {
		parts = append(parts, strconv.FormatInt(uid, 10))
	}
	in := strings.Join(parts, ",")
	threads := countByAuthorForCard("bbs_thread", in, " AND displayorder >= 0")
	posts := countByAuthorForCard("bbs_post", in, "")

	members, _ := CommonModel.RawQuery("SELECT uid, username, group_name, credits FROM bbs_member WHERE uid IN (" + in + ")")
	profiles, _ := CommonModel.RawQuery("SELECT uid, avatar_hash, avatar_url FROM bbs_member_profile WHERE uid IN (" + in + ")")
	profMap := make(map[int64]map[string]interface{}, len(profiles))
	for _, p := range profiles {
		if uid, ok := toInt64Ok(p["uid"]); ok {
			profMap[uid] = p
		}
	}

	cards := make([]UserCard, 0, len(uids))
	seen := make(map[int64]bool, len(uids))
	for _, m := range members {
		uid, ok := toInt64Ok(m["uid"])
		if !ok {
			continue
		}
		seen[uid] = true
		card := UserCard{
			UID:       uid,
			Username:  toStr(m["username"]),
			GroupName: toStr(m["group_name"]),
			Credits:   toInt64(m["credits"]),
			Threads:   threads[uid],
			Posts:     posts[uid],
		}
		card.Replies = card.Posts - card.Threads
		if card.Replies < 0 {
			card.Replies = 0
		}
		if p := profMap[uid]; p != nil {
			card.AvatarHash = toStr(p["avatar_hash"])
			card.AvatarURL = toStr(p["avatar_url"])
		}
		cards = append(cards, card)
	}
	// 会员表无记录但仍有发帖（删号等）时补占位卡片，避免前端一直显示 0/空白。
	for _, uid := range uids {
		if seen[uid] {
			continue
		}
		cards = append(cards, UserCard{
			UID:       uid,
			Username:  "UID" + strconv.FormatInt(uid, 10),
			GroupName: "会员",
			Threads:   threads[uid],
			Posts:     posts[uid],
		})
	}
	return cards
}

func countByAuthorForCard(table, in, extra string) map[int64]int64 {
	out := make(map[int64]int64, 16)
	rows, err := CommonModel.RawQuery("SELECT author_uid AS uid, COUNT(*) AS c FROM " + table + " WHERE author_uid IN (" + in + ")" + extra + " GROUP BY author_uid")
	if err != nil {
		return out
	}
	for _, row := range rows {
		out[toInt64(row["uid"])] = toInt64(row["c"])
	}
	return out
}

func toInt64(v interface{}) int64 {
	n, _ := toInt64Ok(v)
	return n
}

func toInt64Ok(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float64:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		return i, err == nil
	}
	return 0, false
}

func toStr(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
