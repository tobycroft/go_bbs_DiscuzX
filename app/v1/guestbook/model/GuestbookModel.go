package model

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"

	"main.go/common/BaseModel/CommonModel"
)

const (
	GuestbookTable = "bbs_guestbook_message"

	GuestbookMaxContact = 48
	GuestbookMaxContent = 2000
	GuestbookMaxIP      = 64
	// 同一 IP 两次提交的最小间隔（秒），防止留言板被脚本刷屏。
	GuestbookRateSeconds = 30
)

var (
	guestbookHTMLTagRe   = regexp.MustCompile(`<[^>]*>`)
	guestbookControlChar = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)
	// 用 '!' 作为 LIKE 转义符，避开反斜杠在 MySQL 预处理语句与 Go 字符串中的歧义。
	guestbookLikeEscape = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
)

// EnsureGuestbookTable 独立存储站长留言板反馈，不复用帖子/用户表。
func EnsureGuestbookTable() {
	_, _ = CommonModel.RawExec(`CREATE TABLE IF NOT EXISTS bbs_guestbook_message (
		id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
		contact VARCHAR(48) NOT NULL DEFAULT '',
		content TEXT NOT NULL,
		ip VARCHAR(64) NOT NULL DEFAULT '',
		is_read TINYINT NOT NULL DEFAULT 0,
		dateline DATETIME NOT NULL,
		KEY idx_read_time (is_read, dateline),
		KEY idx_ip_time (ip, dateline)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
}

// SanitizeGuestbookInput 清洗留言输入：
// 1. 归一换行并剔除控制字符/NUL；2. 剥离 HTML 标签；3. HTML 实体转义，确保只存纯文本；
// 4. 按 rune 限制长度，联系方式上限 48 位，正文上限 2000 字。
// 返回清洗后的 contact、content 与是否合法（content 不能为空）。
func SanitizeGuestbookInput(rawContact, rawContent string) (string, string, bool) {
	clean := func(s string, maxRunes int) string {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		s = guestbookControlChar.ReplaceAllString(s, "")
		s = guestbookHTMLTagRe.ReplaceAllString(s, "")
		s = html.EscapeString(s)
		s = strings.TrimSpace(s)
		runes := []rune(s)
		if len(runes) > maxRunes {
			s = strings.TrimSpace(string(runes[:maxRunes]))
		}
		return s
	}
	contact := clean(rawContact, GuestbookMaxContact)
	content := clean(rawContent, GuestbookMaxContent)
	if content == "" {
		return "", "", false
	}
	return contact, content, true
}

// SanitizeIP 限制客户端 IP 长度，只保留可见 ASCII 字符。
func SanitizeIP(ip string) string {
	ip = guestbookControlChar.ReplaceAllString(strings.TrimSpace(ip), "")
	runes := []rune(ip)
	if len(runes) > GuestbookMaxIP {
		ip = string(runes[:GuestbookMaxIP])
	}
	return ip
}

// RateLimited 同一 IP 在短时间内重复提交时限流（DB 计数，跨实例生效）。
func RateLimited(ip string) bool {
	if ip == "" {
		return false
	}
	raw, err := CommonModel.RawQueryValue(
		"SELECT COUNT(*) FROM "+GuestbookTable+" WHERE ip = ? AND dateline > DATE_SUB(NOW(), INTERVAL ? SECOND)",
		ip, GuestbookRateSeconds,
	)
	if err != nil {
		return false
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw)), 10, 64)
	return n > 0
}

// InsertGuestbookMessage 写入一条反馈（全部参数化，杜绝 SQL 注入）。
func InsertGuestbookMessage(contact, content, ip string) int64 {
	if _, err := CommonModel.RawExec(
		"INSERT INTO "+GuestbookTable+" (contact, content, ip, is_read, dateline) VALUES (?, ?, ?, 0, NOW())",
		contact, content, ip,
	); err != nil {
		return 0
	}
	return 1
}

// UnreadGuestbookCount 未读反馈数。
func UnreadGuestbookCount() int64 {
	raw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM " + GuestbookTable + " WHERE is_read = 0")
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw)), 10, 64)
	return n
}

// ListGuestbookMessages 按时间倒序分页查询；keyword 同时匹配联系方式、内容与 IP。
// markRead=true 时把全部未读记录标为已读（打开反馈列表即已读）。
func ListGuestbookMessages(keyword string, page, limit int64, markRead bool) ([]map[string]interface{}, int64, int64) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	if page < 1 {
		page = 1
	}
	where := "1 = 1"
	args := []interface{}{}
	if kw := strings.TrimSpace(keyword); kw != "" {
		kw = guestbookLikeEscape.Replace(kw)
		like := "%" + kw + "%"
		where += " AND (contact LIKE ? ESCAPE '!' OR content LIKE ? ESCAPE '!' OR ip LIKE ? ESCAPE '!')"
		args = append(args, like, like, like)
	}
	var total int64
	if raw, err := CommonModel.RawQueryValue("SELECT COUNT(*) FROM "+GuestbookTable+" WHERE "+where, args...); err == nil {
		total, _ = strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw)), 10, 64)
	}
	pageCount := (total + limit - 1) / limit
	queryArgs := append([]interface{}{}, args...)
	queryArgs = append(queryArgs, limit, (page-1)*limit)
	rows, err := CommonModel.RawQuery(
		"SELECT id, contact, content, ip, is_read, dateline FROM "+GuestbookTable+
			" WHERE "+where+" ORDER BY id DESC LIMIT ? OFFSET ?",
		queryArgs...,
	)
	if err != nil {
		return []map[string]interface{}{}, total, pageCount
	}
	if markRead {
		MarkAllGuestbookRead()
		for _, row := range rows {
			row["is_read"] = 1
		}
	}
	return rows, total, pageCount
}

// MarkAllGuestbookRead 将所有未读留言标为已读，返回影响行数。
func MarkAllGuestbookRead() int64 {
	n, err := CommonModel.RawExec("UPDATE " + GuestbookTable + " SET is_read = 1 WHERE is_read = 0")
	if err != nil {
		return 0
	}
	return n
}

// DeleteGuestbookMessages 按 ID 批量删除，ID 全部走占位符参数化。
func DeleteGuestbookMessages(ids []int64) int64 {
	clean := make([]interface{}, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return 0
	}
	placeholders := make([]string, len(clean))
	for i := range clean {
		placeholders[i] = "?"
	}
	n, err := CommonModel.RawExec(
		"DELETE FROM "+GuestbookTable+" WHERE id IN ("+strings.Join(placeholders, ",")+")",
		clean...,
	)
	if err != nil {
		return 0
	}
	return n
}
