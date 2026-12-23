package model

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	neturl "net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz/database"
)

const collectorDateTimeLayout = "2006-01-02 15:04:05"

const (
	collectorSourceForum  = "forum"
	collectorSourceUser   = "user"
	collectorSourceAvatar = "avatar"
	collectorSourceThread = "thread"
	collectorSourcePost   = "post"
)

const collectorMemberTable = "bbs_member"
const collectorMemberProfileTable = "bbs_member_profile"
const collectorMemberCountTable = "bbs_member_count"
const collectorForumGroupTable = "bbs_forum_group"
const collectorSourceMapTable = "bbs_source_map"

var collectorMD5Pattern = regexp.MustCompile(`(?i)[0-9a-f]{32}`)

// CollectorIngestPayload 是论坛端采集器批量写入请求体。
type CollectorIngestPayload struct {
	Forums  []CollectorForum  `json:"forums"`
	Users   []CollectorUser   `json:"users"`
	Avatars []CollectorAvatar `json:"avatars"`
	Threads []CollectorThread `json:"threads"`
}

// CollectorForum 是采集端版块快照。
type CollectorForum struct {
	SourceFID     int64  `json:"source_fid"`
	ParentFID     int64  `json:"parent_fid"`
	GroupID       int64  `json:"group_id"`
	GroupName     string `json:"group_name"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Moderators    string `json:"moderators"`
	IsContainer   bool   `json:"is_container"`
	SubforumCount int64  `json:"subforum_count"`
	DisplayOrder  int64  `json:"display_order"`
}

// CollectorUser 是采集端用户快照。
type CollectorUser struct {
	SourceUID  int64  `json:"source_uid"`
	Username   string `json:"username"`
	GroupName  string `json:"group_name"`
	Credits    int64  `json:"credits"`
	Regdate    string `json:"regdate"`
	Lastvisit  string `json:"lastvisit"`
	Bio        string `json:"bio"`
	Location   string `json:"location"`
	Gender     int64  `json:"gender"`
	Birthday   string `json:"birthday"`
	AvatarURL  string `json:"avatar_url"`
	AvatarHash string `json:"avatar_hash"`
}

// CollectorAvatar 是采集端头像快照。
type CollectorAvatar struct {
	SourceUID  int64  `json:"source_uid"`
	AvatarURL  string `json:"avatar_url"`
	AvatarHash string `json:"avatar_hash"`
}

// CollectorThread 是采集端主题快照，首帖及回帖通过 Posts 一并提交。
type CollectorThread struct {
	SourceTID    int64           `json:"source_tid"`
	FID          int64           `json:"fid"`
	TypeID       int64           `json:"typeid"`
	TypeName     string          `json:"type_name"`
	Title        string          `json:"title"`
	AuthorUID    int64           `json:"author_uid"`
	AuthorName   string          `json:"author_name"`
	Dateline     string          `json:"dateline"`
	Lastpost     string          `json:"lastpost"`
	Lastposter   string          `json:"lastposter"`
	Replies      int64           `json:"replies"`
	Views        int64           `json:"views"`
	DisplayOrder int64           `json:"displayorder"`
	ContentHTML  string          `json:"content_html"`
	ContentText  string          `json:"content_text"`
	Posts        []CollectorPost `json:"posts"`
}

// CollectorPost 是采集端楼层快照。
type CollectorPost struct {
	Position    int64  `json:"position"`
	AuthorUID   int64  `json:"author_uid"`
	AuthorName  string `json:"author_name"`
	Dateline    string `json:"dateline"`
	Subject     string `json:"subject"`
	QuotePID    int64  `json:"quote_pid"`
	ImageCount  int64  `json:"image_count"`
	ContentHTML string `json:"content_html"`
	ContentText string `json:"content_text"`
}

// CollectorIngestStats 是单类数据的写入统计。
type CollectorIngestStats struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// CollectorIngestResult 是批量写入响应 data。
type CollectorIngestResult struct {
	Forums  CollectorIngestStats `json:"forums"`
	Users   CollectorIngestStats `json:"users"`
	Avatars CollectorIngestStats `json:"avatars"`
	Threads CollectorIngestStats `json:"threads"`
	Posts   CollectorIngestStats `json:"posts"`
	Errors  []string             `json:"errors"`
}

type collectorWriteStatus string

const (
	collectorCreated collectorWriteStatus = "created"
	collectorUpdated collectorWriteStatus = "updated"
	collectorSkipped collectorWriteStatus = "skipped"
)

func (s *CollectorIngestStats) record(status collectorWriteStatus) {
	switch status {
	case collectorCreated:
		s.Created++
	case collectorUpdated:
		s.Updated++
	case collectorSkipped:
		s.Skipped++
	default:
		s.Failed++
	}
}

func (r *CollectorIngestResult) addError(format string, args ...interface{}) {
	r.Errors = append(r.Errors, fmt.Sprintf(format, args...))
}

type collectorSourceInfo struct {
	found       bool
	localID     int64
	fingerprint string
}

type collectorPreparedPost struct {
	Source      CollectorPost
	Dateline    string
	ContentHTML string
	ContentText string
}

type collectorPostSnapshot struct {
	Position    int64  `json:"position"`
	AuthorUID   int64  `json:"author_uid"`
	AuthorName  string `json:"author_name"`
	Dateline    string `json:"dateline"`
	Subject     string `json:"subject"`
	QuotePID    int64  `json:"quote_pid"`
	ImageCount  int64  `json:"image_count"`
	ContentHTML string `json:"content_html"`
	ContentText string `json:"content_text"`
}

type collectorThreadSnapshot struct {
	SourceTID    int64                   `json:"source_tid"`
	FID          int64                   `json:"fid"`
	TypeID       int64                   `json:"typeid"`
	TypeName     string                  `json:"type_name"`
	Title        string                  `json:"title"`
	AuthorUID    int64                   `json:"author_uid"`
	AuthorName   string                  `json:"author_name"`
	Dateline     string                  `json:"dateline"`
	Lastpost     string                  `json:"lastpost"`
	Lastposter   string                  `json:"lastposter"`
	Replies      int64                   `json:"replies"`
	Views        int64                   `json:"views"`
	DisplayOrder int64                   `json:"displayorder"`
	ContentHTML  string                  `json:"content_html"`
	ContentText  string                  `json:"content_text"`
	Posts        []collectorPostSnapshot `json:"posts"`
}

type collectorThreadWriteResult struct {
	Thread     collectorWriteStatus
	Posts      []collectorWriteStatus
	NeedIndex  bool
	Tid        int64
	Title      string
	Content    string
	LocalFID   int64 // 本地板块 id，供事务提交后累加计数缓冲
	PostsAdd   int64 // 本次新建的回复数（仅新建才计板块 posts）
	ThreadsAdd int64 // 本次是否新建主题（1/0）
}

// EnsureTables 幂等创建采集器来源映射表，并补齐写入所需的少量扩展列。
func EnsureTables() error {
	db, err := collectorExecDB()
	if err != nil {
		return err
	}
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS " + collectorSourceMapTable + " (" +
		"source_type VARCHAR(32) NOT NULL, " +
		"source_key VARCHAR(191) NOT NULL, " +
		"local_id BIGINT UNSIGNED NOT NULL, " +
		"fingerprint CHAR(64) NOT NULL DEFAULT '', " +
		"PRIMARY KEY (source_type, source_key)" +
		") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4"); err != nil {
		return err
	}
	for _, col := range []struct {
		table      string
		column     string
		definition string
	}{
		{collectorForumGroupTable, "sort_order", "INT NOT NULL DEFAULT 0"},
		{forumTable, "moderators", "VARCHAR(255) NOT NULL DEFAULT ''"},
		{forumTable, "subforum_count", "INT NOT NULL DEFAULT 0"},
		{collectorMemberProfileTable, "avatar_hash", "VARCHAR(64) NOT NULL DEFAULT ''"},
		{collectorMemberProfileTable, "avatar_url", "VARCHAR(500) NOT NULL DEFAULT ''"},
	} {
		if err := collectorEnsureColumn(db, col.table, col.column, col.definition); err != nil {
			return err
		}
	}
	return nil
}

// Ingest 按版块、用户、头像、主题顺序写入；单项失败只记入统计与 errors，不中断整批。
func Ingest(payload CollectorIngestPayload) CollectorIngestResult {
	result := CollectorIngestResult{Errors: []string{}}
	if err := EnsureTables(); err != nil {
		msg := "初始化采集器映射表失败: " + err.Error()
		result.Errors = append(result.Errors, msg)
		result.Forums.Failed += len(payload.Forums)
		result.Users.Failed += len(payload.Users)
		result.Avatars.Failed += len(payload.Avatars)
		result.Threads.Failed += len(payload.Threads)
		for _, thread := range payload.Threads {
			result.Posts.Failed += len(thread.Posts)
		}
		return result
	}

	treeDirty := false
	for i, item := range payload.Forums {
		if item.SourceFID <= 0 {
			result.Forums.Failed++
			result.addError("forums[%d]: source_fid 必须大于 0", i)
			continue
		}
		var status collectorWriteStatus
		err := collectorWithTx(func(tx *sql.Tx) (err error) {
			status, err = collectorUpsertForum(tx, item)
			return err
		})
		if err != nil {
			result.Forums.Failed++
			result.addError("forums[%d] source_fid=%d: %v", i, item.SourceFID, err)
			continue
		}
		result.Forums.record(status)
		if status != collectorSkipped {
			treeDirty = true
		}
	}
	if treeDirty {
		// 版块名称/分组/moderators 可能变化：事务提交后再失效版块树与权限快照缓存。
		InvalidateForumTree()
		InvalidateAllRoleCaches()
	}

	for i, item := range payload.Users {
		if item.SourceUID <= 0 || strings.TrimSpace(item.Username) == "" {
			result.Users.Failed++
			result.addError("users[%d]: source_uid 与 username 不能为空", i)
			continue
		}
		var status collectorWriteStatus
		err := collectorWithTx(func(tx *sql.Tx) (err error) {
			status, err = collectorUpsertUser(tx, item)
			return err
		})
		if err != nil {
			result.Users.Failed++
			result.addError("users[%d] source_uid=%d: %v", i, item.SourceUID, err)
			continue
		}
		result.Users.record(status)
	}

	for i, item := range payload.Avatars {
		if item.SourceUID <= 0 {
			result.Avatars.Failed++
			result.addError("avatars[%d]: source_uid 必须大于 0", i)
			continue
		}
		var status collectorWriteStatus
		err := collectorWithTx(func(tx *sql.Tx) (err error) {
			status, err = collectorUpsertAvatar(tx, item)
			return err
		})
		if err != nil {
			result.Avatars.Failed++
			result.addError("avatars[%d] source_uid=%d: %v", i, item.SourceUID, err)
			continue
		}
		result.Avatars.record(status)
	}

	// 采集器写入后按 tid 精确失效主题详情缓存，并标记首页看板需要重建；
	// 未变化的主题（skipped）不动缓存，避免整库重跑时把缓存全部打穿。
	dashboardDirty := false
	for i, item := range payload.Threads {
		if item.SourceTID <= 0 || item.FID <= 0 || strings.TrimSpace(item.Title) == "" {
			result.Threads.Failed++
			result.Posts.Failed += len(item.Posts)
			result.addError("threads[%d]: source_tid、fid 与 title 不能为空", i)
			continue
		}
		var write collectorThreadWriteResult
		err := collectorWithTx(func(tx *sql.Tx) (err error) {
			write, err = collectorUpsertThread(tx, item)
			return err
		})
		if err != nil {
			result.Threads.Failed++
			result.Posts.Failed += len(item.Posts)
			result.addError("threads[%d] source_tid=%d: %v", i, item.SourceTID, err)
			continue
		}
		// 事务已提交，此时累加板块计数缓冲，避免回滚导致计数虚高。
		addForumCount(write.LocalFID, write.PostsAdd, write.ThreadsAdd)
		// 新到主题触发版块「有新帖」提示；仅更新已有主题的回复不算。
		if write.Thread == collectorCreated {
			MarkForumNewThread(write.LocalFID)
		}
		result.Threads.record(write.Thread)
		for _, postStatus := range write.Posts {
			result.Posts.record(postStatus)
		}
		if write.NeedIndex {
			IndexThread(write.Tid, write.Title, write.Content)
		}
		if write.Thread != collectorSkipped {
			InvalidateThread(write.Tid)
			dashboardDirty = true
		}
	}

	if dashboardDirty {
		ScheduleDashboardRefresh()
	}
	return result
}

func collectorExecDB() (*sql.DB, error) {
	if database.Database == nil {
		return nil, errors.New("数据库未配置")
	}
	db := database.Database.GetExecuteDB()
	if db == nil {
		return nil, errors.New("写数据库连接不可用")
	}
	return db, nil
}

// 事务重试参数：同一板块(fid)下不同主题并发写入 bbs_forum 计数时，
// InnoDB RR 下先快照读再 UPDATE 会触发 1020（Record has changed since last read），
// 1213（死锁）同属可安全重试的瞬时冲突。整个事务回滚后重试是幂等的，
// 因为 collector 侧写入均为按 source map 的 upsert / 存在性判断，不会重复累加。
const (
	collectorTxMaxAttempts = 5
	collectorTxBaseDelay   = 20 * time.Millisecond
	collectorTxMaxDelay    = 400 * time.Millisecond
)

// isCollectorRetryableTxErr 判断是否为可安全重试的事务级瞬时错误。
// 优先用驱动的结构化错误码，失败时回退到文本匹配（兼容被包装的错误）。
func isCollectorRetryableTxErr(err error) bool {
	if err == nil {
		return false
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1020 || me.Number == 1213
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "record has changed since last read") ||
		strings.Contains(msg, "error 1020") ||
		strings.Contains(msg, "deadlock") ||
		strings.Contains(msg, "error 1213")
}

// collectorTxBackoff 指数退避 + 抖动，避免并发事务同步重试再次相撞。
func collectorTxBackoff(attempt int) time.Duration {
	d := collectorTxBaseDelay * time.Duration(1<<uint(attempt))
	if d > collectorTxMaxDelay {
		d = collectorTxMaxDelay
	}
	// ±50% 抖动
	jitter := int64(d) / 2
	if jitter > 0 {
		d += time.Duration(rand.Int63n(jitter*2) - jitter)
	}
	if d > collectorTxMaxDelay {
		d = collectorTxMaxDelay
	}
	if d < 0 {
		d = collectorTxBaseDelay
	}
	return d
}

// collectorTxRetry 对可重试的事务冲突做指数退避重试。attempt 每次开一个全新事务；
// 非冲突错误立即返回，冲突重试耗尽后返回最后一次错误。
func collectorTxRetry(attempt func() error) error {
	var lastErr error
	for i := 0; i < collectorTxMaxAttempts; i++ {
		if i > 0 {
			time.Sleep(collectorTxBackoff(i - 1))
		}
		lastErr = attempt()
		if lastErr == nil || !isCollectorRetryableTxErr(lastErr) {
			return lastErr
		}
	}
	return lastErr
}

func collectorWithTx(fn func(*sql.Tx) error) error {
	db, err := collectorExecDB()
	if err != nil {
		return err
	}
	return collectorTxRetry(func() error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		err = fn(tx)
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			_ = tx.Rollback()
		}
		return err
	})
}

func collectorEnsureColumn(db *sql.DB, table, column, definition string) error {
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?", table, column).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	_, err = db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + definition)
	return err
}

func collectorSourceState(tx *sql.Tx, sourceType, sourceKey string) (collectorSourceInfo, error) {
	var state collectorSourceInfo
	err := tx.QueryRow("SELECT local_id, fingerprint FROM "+collectorSourceMapTable+" WHERE source_type = ? AND source_key = ?", sourceType, sourceKey).Scan(&state.localID, &state.fingerprint)
	if err == sql.ErrNoRows {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	state.found = true
	return state, nil
}

func collectorSaveSourceMap(tx *sql.Tx, sourceType, sourceKey string, localID int64, fingerprint string) error {
	_, err := tx.Exec("INSERT INTO "+collectorSourceMapTable+" (source_type, source_key, local_id, fingerprint) VALUES (?,?,?,?)"+
		" ON DUPLICATE KEY UPDATE local_id = VALUES(local_id), fingerprint = VALUES(fingerprint)",
		sourceType, sourceKey, localID, fingerprint)
	return err
}

func collectorSourceKey(prefix string, id int64) string {
	return prefix + strconv.FormatInt(id, 10)
}

func collectorFingerprint(value interface{}) string {
	data, err := json.Marshal(value)
	if err != nil {
		data = []byte(fmt.Sprintf("%v", value))
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func collectorDateTime(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	for _, layout := range []string{collectorDateTimeLayout, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Format(collectorDateTimeLayout)
		}
	}
	return value
}

func collectorDBDateTime(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// collectorDBDate 把空日期转成 NULL，避免写入 DATE 列时出现 Incorrect date value: ”。
func collectorDBDate(value string) interface{} {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func collectorAvatarHash(hash, avatarURL string) (string, error) {
	hash = strings.TrimSpace(hash)
	if hash != "" {
		if len(hash) != 32 || !collectorMD5Pattern.MatchString(hash) {
			return "", errors.New("avatar_hash 必须是 32 位 md5")
		}
		return strings.ToLower(hash), nil
	}
	name := strings.TrimSpace(avatarURL)
	if parsed, err := neturl.Parse(name); err == nil && parsed.Path != "" {
		name = path.Base(parsed.Path)
	}
	if found := collectorMD5Pattern.FindString(name); found != "" {
		return strings.ToLower(found), nil
	}
	return "", nil
}

func collectorInsert(tx *sql.Tx, table string, values map[string]interface{}) (int64, error) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	placeholders := make([]string, len(keys))
	args := make([]interface{}, len(keys))
	for i, key := range keys {
		placeholders[i] = "?"
		args[i] = values[key]
	}
	result, err := tx.Exec("INSERT INTO "+table+" ("+strings.Join(keys, ",")+") VALUES ("+strings.Join(placeholders, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func collectorUpsert(tx *sql.Tx, table, keyColumn string, keyValue int64, insertValues, updateValues map[string]interface{}) (bool, error) {
	var exists int
	err := tx.QueryRow("SELECT 1 FROM "+table+" WHERE "+keyColumn+" = ? LIMIT 1", keyValue).Scan(&exists)
	if err == sql.ErrNoRows {
		values := map[string]interface{}{keyColumn: keyValue}
		for key, value := range insertValues {
			values[key] = value
		}
		_, err = collectorInsert(tx, table, values)
		return true, err
	}
	if err != nil {
		return false, err
	}
	if len(updateValues) == 0 {
		return false, nil
	}
	keys := make([]string, 0, len(updateValues))
	for key := range updateValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	sets := make([]string, len(keys))
	args := make([]interface{}, 0, len(keys)+1)
	for i, key := range keys {
		sets[i] = key + " = ?"
		args = append(args, updateValues[key])
	}
	args = append(args, keyValue)
	_, err = tx.Exec("UPDATE "+table+" SET "+strings.Join(sets, ", ")+" WHERE "+keyColumn+" = ?", args...)
	return false, err
}

func collectorUpsertForum(tx *sql.Tx, item CollectorForum) (collectorWriteStatus, error) {
	fingerprint := collectorFingerprint(item)
	sourceKey := collectorSourceKey("f:", item.SourceFID)
	source, err := collectorSourceState(tx, collectorSourceForum, sourceKey)
	if err != nil {
		return "", err
	}
	if source.found && source.fingerprint == fingerprint {
		return collectorSkipped, nil
	}

	parentFID, err := collectorResolveParentForum(tx, item.ParentFID)
	if err != nil {
		return "", err
	}
	groupName := strings.TrimSpace(item.GroupName)
	if groupName == "" {
		groupName = "默认分组"
	}
	if item.GroupID > 0 {
		groupValues := map[string]interface{}{
			"name":       groupName,
			"sort_order": item.GroupID,
		}
		if _, err = collectorUpsert(tx, collectorForumGroupTable, "group_id", item.GroupID, groupValues, groupValues); err != nil {
			return "", err
		}
	}

	localFID := source.localID
	existed := false
	if source.found && localFID > 0 {
		err = tx.QueryRow("SELECT fid FROM "+forumTable+" WHERE fid = ?", localFID).Scan(&localFID)
		if err == nil {
			existed = true
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}
	if !existed && (!source.found || localFID <= 0) {
		err = tx.QueryRow("SELECT fid FROM "+forumTable+" WHERE fid = ?", item.SourceFID).Scan(&localFID)
		if err == nil {
			existed = true
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}
	if !existed {
		localFID = item.SourceFID
		if localFID <= 0 {
			return "", errors.New("无法分配本地 fid")
		}
	}
	if parentFID == localFID {
		parentFID = 0
	}

	values := map[string]interface{}{
		"parent_fid":     parentFID,
		"group_id":       item.GroupID,
		"name":           strings.TrimSpace(item.Name),
		"description":    item.Description,
		"moderators":     item.Moderators,
		"is_container":   item.IsContainer,
		"subforum_count": item.SubforumCount,
		"display_order":  item.DisplayOrder,
	}
	if _, err = collectorUpsert(tx, forumTable, "fid", localFID, values, values); err != nil {
		return "", err
	}
	if err = collectorSaveSourceMap(tx, collectorSourceForum, sourceKey, localFID, fingerprint); err != nil {
		return "", err
	}
	if existed {
		return collectorUpdated, nil
	}
	return collectorCreated, nil
}

func collectorResolveParentForum(tx *sql.Tx, sourceFID int64) (int64, error) {
	if sourceFID <= 0 {
		return 0, nil
	}
	sourceKey := collectorSourceKey("f:", sourceFID)
	source, err := collectorSourceState(tx, collectorSourceForum, sourceKey)
	if err != nil {
		return 0, err
	}
	if source.found && source.localID > 0 {
		return source.localID, nil
	}
	var localFID int64
	err = tx.QueryRow("SELECT fid FROM "+forumTable+" WHERE fid = ?", sourceFID).Scan(&localFID)
	if err == nil {
		if err = collectorSaveSourceMap(tx, collectorSourceForum, sourceKey, localFID, ""); err != nil {
			return 0, err
		}
		return localFID, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	// 历史数据的源 fid 与本地 fid 一致；父版块尚未入库时保留源值，
	// 待后续 forums 批次写入后由下一次指纹更新修正。
	return sourceFID, nil
}

func collectorUpsertUser(tx *sql.Tx, item CollectorUser) (collectorWriteStatus, error) {
	avatarHash, err := collectorAvatarHash(item.AvatarHash, item.AvatarURL)
	if err != nil {
		return "", err
	}
	regdate := collectorDateTime(item.Regdate)
	lastvisit := collectorDateTime(item.Lastvisit)
	groupName := strings.TrimSpace(item.GroupName)
	if groupName == "" {
		groupName = "会员"
	}
	username := strings.TrimSpace(item.Username)
	snapshot := struct {
		SourceUID  int64  `json:"source_uid"`
		Username   string `json:"username"`
		GroupName  string `json:"group_name"`
		Credits    int64  `json:"credits"`
		Regdate    string `json:"regdate"`
		Lastvisit  string `json:"lastvisit"`
		Bio        string `json:"bio"`
		Location   string `json:"location"`
		Gender     int64  `json:"gender"`
		Birthday   string `json:"birthday"`
		AvatarURL  string `json:"avatar_url"`
		AvatarHash string `json:"avatar_hash"`
	}{item.SourceUID, username, groupName, item.Credits, regdate, lastvisit, item.Bio, item.Location, item.Gender, item.Birthday, item.AvatarURL, avatarHash}
	fingerprint := collectorFingerprint(snapshot)
	sourceKey := collectorSourceKey("u:", item.SourceUID)
	source, err := collectorSourceState(tx, collectorSourceUser, sourceKey)
	if err != nil {
		return "", err
	}
	if source.found && source.fingerprint == fingerprint {
		return collectorSkipped, nil
	}

	now := time.Now().Format(collectorDateTimeLayout)
	localUID := source.localID
	existed := false
	if source.found && localUID > 0 {
		err = tx.QueryRow("SELECT uid FROM "+collectorMemberTable+" WHERE uid = ?", localUID).Scan(&localUID)
		if err == nil {
			existed = true
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}
	if !existed {
		err = tx.QueryRow("SELECT uid FROM "+collectorMemberTable+" WHERE uid = ?", item.SourceUID).Scan(&localUID)
		if err == nil {
			existed = true
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}
	if !existed {
		err = tx.QueryRow("SELECT uid FROM "+collectorMemberTable+" WHERE username = ?", username).Scan(&localUID)
		if err == nil {
			existed = true
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}
	if !existed {
		localUID = item.SourceUID
	}

	memberValues := map[string]interface{}{
		"group_name": groupName,
		"credits":    item.Credits,
		"regdate":    collectorDBDateTime(regdate, now),
		"lastvisit":  collectorDBDateTime(lastvisit, now),
		"updated_at": now,
	}
	// bbs_member.uk_username 是唯一索引：源站重名用户（历史数据里已经有 '幸福５'、
	// '寒风1' 这类同名的两个账号）如果照原样写 username，整条 upsert 会报 1062，
	// 这些用户就永远同步不上。规则：已存在用户保留本地用户名不覆盖；新建用户重名时
	// 追加来源 uid 后缀，保证一定能落库。
	taken, takenErr := collectorUsernameTaken(tx, username, localUID)
	if takenErr != nil {
		return "", takenErr
	}
	updateValues := memberValues
	insertValues := map[string]interface{}{}
	for k, v := range memberValues {
		insertValues[k] = v
	}
	switch {
	case !taken:
		memberValues["username"] = username
		insertValues["username"] = username
		updateValues = memberValues
	case existed:
		// 保留本地已有用户名，其余字段照常更新
		updateValues = memberValues
	default:
		suffixed := collectorAvailableUsername(tx, username, item.SourceUID)
		insertValues["username"] = suffixed
		updateValues["username"] = suffixed
		memberValues["username"] = suffixed
	}
	if _, err = collectorUpsert(tx, collectorMemberTable, "uid", localUID, insertValues, updateValues); err != nil {
		return "", err
	}
	if _, err = tx.Exec("INSERT IGNORE INTO "+collectorMemberCountTable+" (uid) VALUES (?)", localUID); err != nil {
		return "", err
	}
	profileValues := map[string]interface{}{
		"bio":        item.Bio,
		"location":   item.Location,
		"gender":     item.Gender,
		"birthday":   collectorDBDate(item.Birthday),
		"updated_at": now,
	}
	// 用户快照没有头像字段时保留已有头像，避免基础用户资料覆盖已上传的 AOSS 头像。
	if avatarHash != "" || strings.TrimSpace(item.AvatarURL) != "" {
		profileValues["avatar_hash"] = avatarHash
		profileValues["avatar_url"] = item.AvatarURL
	}
	if _, err = collectorUpsert(tx, collectorMemberProfileTable, "uid", localUID, profileValues, profileValues); err != nil {
		return "", err
	}
	if err = collectorSaveSourceMap(tx, collectorSourceUser, sourceKey, localUID, fingerprint); err != nil {
		return "", err
	}
	if existed {
		return collectorUpdated, nil
	}
	return collectorCreated, nil
}

// collectorUsernameTaken 判断用户名是否已被其它本地用户占用（bbs_member.uk_username 唯一）。
func collectorUsernameTaken(tx *sql.Tx, username string, localUID int64) (bool, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return false, nil
	}
	var uid int64
	err := tx.QueryRow("SELECT uid FROM "+collectorMemberTable+" WHERE username = ? AND uid <> ? LIMIT 1", username, localUID).Scan(&uid)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// collectorAvailableUsername 重名时生成 name#来源uid、name#来源uid-2 …… 直到不冲突。
func collectorAvailableUsername(tx *sql.Tx, username string, sourceUID int64) string {
	candidate := fmt.Sprintf("%s#%d", username, sourceUID)
	for i := 2; i <= 5; i++ {
		taken, err := collectorUsernameTaken(tx, candidate, 0)
		if err == nil && !taken {
			return candidate
		}
		candidate = fmt.Sprintf("%s#%d-%d", username, sourceUID, i)
	}
	return candidate
}

func collectorUpsertAvatar(tx *sql.Tx, item CollectorAvatar) (collectorWriteStatus, error) {
	avatarHash, err := collectorAvatarHash(item.AvatarHash, item.AvatarURL)
	if err != nil {
		return "", err
	}
	snapshot := struct {
		SourceUID  int64  `json:"source_uid"`
		AvatarURL  string `json:"avatar_url"`
		AvatarHash string `json:"avatar_hash"`
	}{item.SourceUID, item.AvatarURL, avatarHash}
	fingerprint := collectorFingerprint(snapshot)
	sourceKey := collectorSourceKey("u:", item.SourceUID)
	source, err := collectorSourceState(tx, collectorSourceAvatar, sourceKey)
	if err != nil {
		return "", err
	}
	if source.found && source.fingerprint == fingerprint {
		return collectorSkipped, nil
	}

	localUID, err := collectorResolveUser(tx, item.SourceUID, "")
	if err != nil {
		return "", err
	}
	var profileProbe int
	existed := false
	err = tx.QueryRow("SELECT 1 FROM "+collectorMemberProfileTable+" WHERE uid = ?", localUID).Scan(&profileProbe)
	if err == nil {
		existed = true
	} else if err != sql.ErrNoRows {
		return "", err
	}
	values := map[string]interface{}{
		"avatar_hash": avatarHash,
		"avatar_url":  item.AvatarURL,
		"updated_at":  time.Now().Format(collectorDateTimeLayout),
	}
	if _, err = collectorUpsert(tx, collectorMemberProfileTable, "uid", localUID, values, values); err != nil {
		return "", err
	}
	if err = collectorSaveSourceMap(tx, collectorSourceAvatar, sourceKey, localUID, fingerprint); err != nil {
		return "", err
	}
	if existed {
		return collectorUpdated, nil
	}
	return collectorCreated, nil
}

func collectorResolveUser(tx *sql.Tx, sourceUID int64, username string) (int64, error) {
	if sourceUID <= 0 {
		return 0, errors.New("source_uid 必须大于 0")
	}
	sourceKey := collectorSourceKey("u:", sourceUID)
	source, err := collectorSourceState(tx, collectorSourceUser, sourceKey)
	if err != nil {
		return 0, err
	}
	if source.found && source.localID > 0 {
		return source.localID, nil
	}
	var localUID int64
	err = tx.QueryRow("SELECT uid FROM "+collectorMemberTable+" WHERE uid = ?", sourceUID).Scan(&localUID)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	if err != nil && strings.TrimSpace(username) != "" {
		err = tx.QueryRow("SELECT uid FROM "+collectorMemberTable+" WHERE username = ?", strings.TrimSpace(username)).Scan(&localUID)
	}
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, fmt.Errorf("用户 %d 未找到本地映射", sourceUID)
		}
		return 0, err
	}
	if err = collectorSaveSourceMap(tx, collectorSourceUser, sourceKey, localUID, ""); err != nil {
		return 0, err
	}
	return localUID, nil
}

func collectorResolveForum(tx *sql.Tx, sourceFID int64) (int64, error) {
	if sourceFID <= 0 {
		return 0, errors.New("fid 必须大于 0")
	}
	sourceKey := collectorSourceKey("f:", sourceFID)
	source, err := collectorSourceState(tx, collectorSourceForum, sourceKey)
	if err != nil {
		return 0, err
	}
	if source.found && source.localID > 0 {
		return source.localID, nil
	}
	var localFID int64
	err = tx.QueryRow("SELECT fid FROM "+forumTable+" WHERE fid = ?", sourceFID).Scan(&localFID)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, fmt.Errorf("版块 %d 未找到本地映射", sourceFID)
		}
		return 0, err
	}
	if err = collectorSaveSourceMap(tx, collectorSourceForum, sourceKey, localFID, ""); err != nil {
		return 0, err
	}
	return localFID, nil
}

func collectorPreparePosts(item CollectorThread) ([]collectorPreparedPost, error) {
	posts := make([]collectorPreparedPost, 0, len(item.Posts)+1)
	hasFirst := false
	for _, post := range item.Posts {
		if post.Position == 1 {
			hasFirst = true
		}
		posts = append(posts, collectorPreparedPost{
			Source:      post,
			Dateline:    collectorDateTime(post.Dateline),
			ContentHTML: AossTempUrl.Canonicalize(post.ContentHTML),
			ContentText: strings.TrimSpace(post.ContentText),
		})
	}
	if !hasFirst {
		posts = append(posts, collectorPreparedPost{
			Source: CollectorPost{
				Position:   1,
				AuthorUID:  item.AuthorUID,
				AuthorName: item.AuthorName,
				Subject:    item.Title,
			},
			Dateline:    collectorDateTime(item.Dateline),
			ContentHTML: AossTempUrl.Canonicalize(item.ContentHTML),
			ContentText: strings.TrimSpace(item.ContentText),
		})
	}
	sort.Slice(posts, func(i, j int) bool { return posts[i].Source.Position < posts[j].Source.Position })
	seen := make(map[int64]bool, len(posts))
	for _, post := range posts {
		if post.Source.Position <= 0 {
			return nil, errors.New("楼层 position 必须大于 0")
		}
		if seen[post.Source.Position] {
			return nil, fmt.Errorf("楼层 position=%d 重复", post.Source.Position)
		}
		seen[post.Source.Position] = true
	}
	return posts, nil
}

func collectorUpsertThread(tx *sql.Tx, item CollectorThread) (collectorThreadWriteResult, error) {
	result := collectorThreadWriteResult{Posts: []collectorWriteStatus{}}
	prepared, err := collectorPreparePosts(item)
	if err != nil {
		return result, err
	}
	snapshots := make([]collectorPostSnapshot, 0, len(prepared))
	for _, post := range prepared {
		snapshots = append(snapshots, collectorPostSnapshot{
			Position:    post.Source.Position,
			AuthorUID:   post.Source.AuthorUID,
			AuthorName:  post.Source.AuthorName,
			Dateline:    post.Dateline,
			Subject:     post.Source.Subject,
			QuotePID:    post.Source.QuotePID,
			ImageCount:  post.Source.ImageCount,
			ContentHTML: post.ContentHTML,
			ContentText: post.ContentText,
		})
	}
	dateline := collectorDateTime(item.Dateline)
	lastpost := collectorDateTime(item.Lastpost)
	snapshot := collectorThreadSnapshot{
		SourceTID:    item.SourceTID,
		FID:          item.FID,
		TypeID:       item.TypeID,
		TypeName:     item.TypeName,
		Title:        strings.TrimSpace(item.Title),
		AuthorUID:    item.AuthorUID,
		AuthorName:   item.AuthorName,
		Dateline:     dateline,
		Lastpost:     lastpost,
		Lastposter:   item.Lastposter,
		Replies:      item.Replies,
		Views:        item.Views,
		DisplayOrder: item.DisplayOrder,
		ContentHTML:  AossTempUrl.Canonicalize(item.ContentHTML),
		ContentText:  strings.TrimSpace(item.ContentText),
		Posts:        snapshots,
	}
	fingerprint := collectorFingerprint(snapshot)
	sourceKey := collectorSourceKey("t:", item.SourceTID)
	source, err := collectorSourceState(tx, collectorSourceThread, sourceKey)
	if err != nil {
		return result, err
	}
	if source.found && source.fingerprint == fingerprint {
		result.Thread = collectorSkipped
		for range prepared {
			result.Posts = append(result.Posts, collectorSkipped)
		}
		return result, nil
	}

	localFID, err := collectorResolveForum(tx, item.FID)
	if err != nil {
		return result, err
	}
	now := time.Now().Format(collectorDateTimeLayout)
	localAuthorUID, err := collectorResolveUser(tx, item.AuthorUID, item.AuthorName)
	if err != nil {
		return result, err
	}
	postAuthors := make(map[int64]int64, len(prepared))
	for _, post := range prepared {
		uid := post.Source.AuthorUID
		if uid <= 0 {
			uid = item.AuthorUID
		}
		localUID, resolveErr := collectorResolveUser(tx, uid, post.Source.AuthorName)
		if resolveErr != nil {
			return result, resolveErr
		}
		postAuthors[post.Source.Position] = localUID
	}

	localTID := source.localID
	threadExisted := false
	if source.found && localTID > 0 {
		err = tx.QueryRow("SELECT tid FROM "+threadTable+" WHERE tid = ?", localTID).Scan(&localTID)
		if err == nil {
			threadExisted = true
		} else if err != sql.ErrNoRows {
			return result, err
		}
	}
	if !threadExisted {
		err = tx.QueryRow("SELECT tid FROM "+threadTable+" WHERE tid = ?", item.SourceTID).Scan(&localTID)
		if err == nil {
			threadExisted = true
		} else if err != sql.ErrNoRows {
			return result, err
		}
	}
	if !threadExisted {
		localTID = item.SourceTID
	}

	threadValues := map[string]interface{}{
		"fid":          localFID,
		"typeid":       item.TypeID,
		"type_name":    item.TypeName,
		"title":        snapshot.Title,
		"author_uid":   localAuthorUID,
		"author_name":  item.AuthorName,
		"dateline":     collectorDBDateTime(dateline, now),
		"lastpost":     collectorDBDateTime(lastpost, collectorDBDateTime(dateline, now)),
		"lastposter":   collectorDBDateTime(strings.TrimSpace(item.Lastposter), item.AuthorName),
		"replies":      item.Replies,
		"views":        item.Views,
		"displayorder": item.DisplayOrder,
		"read_level":   int64(0),
		"audit_status": int64(1),
		"updated_at":   now,
	}
	threadInsert := map[string]interface{}{"first_pid": int64(0), "created_at": now}
	for key, value := range threadValues {
		threadInsert[key] = value
	}
	threadCreated, err := collectorUpsert(tx, threadTable, "tid", localTID, threadInsert, threadValues)
	if err != nil {
		return result, err
	}
	fieldValues := map[string]interface{}{
		"content_html": snapshot.ContentHTML,
		"content_text": snapshot.ContentText,
	}
	if _, err = collectorUpsert(tx, threadFieldTable, "tid", localTID, fieldValues, fieldValues); err != nil {
		return result, err
	}

	indexParts := make([]string, 0, len(prepared)+1)
	if snapshot.ContentText != "" {
		indexParts = append(indexParts, snapshot.ContentText)
	}
	for i := range prepared {
		postSnapshot := snapshots[i]
		postSourceKey := collectorSourceKey("p:", item.SourceTID) + ":" + strconv.FormatInt(postSnapshot.Position, 10)
		postSource, sourceErr := collectorSourceState(tx, collectorSourcePost, postSourceKey)
		if sourceErr != nil {
			return result, sourceErr
		}
		if postSource.found && postSource.fingerprint == collectorFingerprint(postSnapshot) {
			result.Posts = append(result.Posts, collectorSkipped)
			if postSnapshot.ContentText != "" {
				indexParts = append(indexParts, postSnapshot.ContentText)
			}
			continue
		}

		postValues := map[string]interface{}{
			"tid":         localTID,
			"position":    postSnapshot.Position,
			"author_uid":  postAuthors[postSnapshot.Position],
			"author_name": collectorDBDateTime(strings.TrimSpace(postSnapshot.AuthorName), item.AuthorName),
			"dateline":    collectorDBDateTime(postSnapshot.Dateline, now),
			"subject":     collectorDBDateTime(strings.TrimSpace(postSnapshot.Subject), snapshot.Title),
			"quote_pid":   postSnapshot.QuotePID,
			"image_count": postSnapshot.ImageCount,
		}
		pid, pidFound, findErr := collectorFindPostPID(tx, localTID, postSnapshot.Position)
		if findErr != nil {
			return result, findErr
		}
		if pidFound {
			if _, err = collectorUpsert(tx, postTable, "pid", pid, nil, postValues); err != nil {
				return result, err
			}
		} else {
			postInsert := map[string]interface{}{"created_at": now}
			for key, value := range postValues {
				postInsert[key] = value
			}
			pid, err = collectorInsert(tx, postTable, postInsert)
			if err != nil {
				return result, err
			}
		}
		if _, err = collectorUpsert(tx, postFieldTable, "pid", pid, fieldValuesForPost(postSnapshot), fieldValuesForPost(postSnapshot)); err != nil {
			return result, err
		}
		if postSnapshot.Position == 1 {
			if _, err = tx.Exec("UPDATE "+threadTable+" SET first_pid = ? WHERE tid = ?", pid, localTID); err != nil {
				return result, err
			}
		}
		if err = collectorSaveSourceMap(tx, collectorSourcePost, postSourceKey, pid, collectorFingerprint(postSnapshot)); err != nil {
			return result, err
		}
		if !pidFound {
			// 板块计数不在事务内 UPDATE，避免同板块并发事务对共享计数行先读后写触发 1020；
			// 改为返回增量，由调用方在事务提交成功后累加到进程内计数缓冲。
			result.PostsAdd++
			if postSnapshot.Position > 1 {
				if _, err = tx.Exec("UPDATE "+collectorMemberCountTable+" SET replies = replies + 1 WHERE uid = ?", postAuthors[postSnapshot.Position]); err != nil {
					return result, err
				}
			}
		}
		if pidFound {
			result.Posts = append(result.Posts, collectorUpdated)
		} else {
			result.Posts = append(result.Posts, collectorCreated)
		}
		if postSnapshot.ContentText != "" {
			indexParts = append(indexParts, postSnapshot.ContentText)
		}
	}
	if threadCreated {
		// 同上：板块计数走缓冲，事务内只保留成员计数（按 uid 分散，冲突概率极低）。
		result.ThreadsAdd = 1
		if _, err = tx.Exec("UPDATE "+collectorMemberCountTable+" SET threads = threads + 1 WHERE uid = ?", localAuthorUID); err != nil {
			return result, err
		}
	}
	if err = collectorSaveSourceMap(tx, collectorSourceThread, sourceKey, localTID, fingerprint); err != nil {
		return result, err
	}
	if threadCreated {
		result.Thread = collectorCreated
	} else {
		result.Thread = collectorUpdated
	}
	result.NeedIndex = true
	result.Tid = localTID
	result.Title = snapshot.Title
	result.Content = strings.Join(indexParts, "\n")
	result.LocalFID = localFID
	return result, nil
}

func fieldValuesForPost(post collectorPostSnapshot) map[string]interface{} {
	return map[string]interface{}{
		"content_html": post.ContentHTML,
		"content_text": post.ContentText,
	}
}

func collectorFindPostPID(tx *sql.Tx, tid, position int64) (int64, bool, error) {
	var pid int64
	err := tx.QueryRow("SELECT pid FROM "+postTable+" WHERE tid = ? AND position = ? LIMIT 1", tid, position).Scan(&pid)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return pid, true, nil
}
