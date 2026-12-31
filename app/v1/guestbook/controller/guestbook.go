package controller

import (
	"bytes"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"main.go/app/v1/guestbook/model"
	"main.go/extend/AossCaptcha"
	"main.go/tuuz/RET"
)

// GuestbookController 站长留言板公开接口：验证码 + 留言提交，无需登录。
func GuestbookController(route *gin.RouterGroup) {
	model.EnsureGuestbookTable()
	route.POST("/message", submitGuestbook)
}

// submitGuestbook 校验 GIF 动态验证码后清洗并落库；所有字段参数化写入。
func submitGuestbook(c *gin.Context) {
	if err := AossCaptcha.Check(c.PostForm("captcha_id"), c.PostForm("captcha_code")); err != nil {
		RET.Fail(c, 400, nil, "验证码错误或已失效")
		return
	}
	contact, content, ok := model.SanitizeGuestbookInput(c.PostForm("contact"), c.PostForm("content"))
	if !ok {
		RET.Fail(c, 400, nil, "请填写留言内容")
		return
	}
	ip := model.SanitizeIP(c.ClientIP())
	if model.RateLimited(ip) {
		RET.Fail(c, 429, nil, "提交过于频繁，请稍后再试")
		return
	}
	if model.InsertGuestbookMessage(contact, content, ip) <= 0 {
		RET.Fail(c, 500, nil, "留言提交失败")
		return
	}
	RET.Success(c, 0, map[string]interface{}{"ok": true}, "留言已提交")
}

// AdminGuestbookMessages 站长查看反馈列表：支持关键词搜索、分页，打开即已读。
func AdminGuestbookMessages(c *gin.Context) {
	page, _ := strconv.ParseInt(c.Query("page"), 10, 64)
	limit, _ := strconv.ParseInt(c.Query("limit"), 10, 64)
	markRead := c.Query("mark_read") == "1"
	list, total, pageCount := model.ListGuestbookMessages(c.Query("q"), page, limit, markRead)
	RET.Success(c, 0, map[string]interface{}{
		"list":       list,
		"total":      total,
		"page":       maxInt64(1, page),
		"page_count": pageCount,
		"unread":     model.UnreadGuestbookCount(),
	}, nil)
}

// AdminGuestbookMarkRead 一键将全部留言标为已读。
func AdminGuestbookMarkRead(c *gin.Context) {
	n := model.MarkAllGuestbookRead()
	RET.Success(c, 0, map[string]interface{}{"updated": n}, "已标记为已读")
}

// AdminGuestbookDelete 批量删除：校验全部 ID 为正整数后参数化删除。
func AdminGuestbookDelete(c *gin.Context) {
	ids, ok := parseGuestbookIDs(c)
	if !ok || len(ids) == 0 {
		RET.Fail(c, 400, nil, "请选择要删除的留言")
		return
	}
	if len(ids) > 200 {
		RET.Fail(c, 400, nil, "单次最多删除 200 条")
		return
	}
	n := model.DeleteGuestbookMessages(ids)
	RET.Success(c, 0, map[string]interface{}{"deleted": n}, "已删除所选留言")
}

type guestbookDeleteBody struct {
	IDs interface{} `json:"ids"`
}

func parseGuestbookIDs(c *gin.Context) ([]int64, bool) {
	ct := strings.ToLower(c.ContentType())
	if strings.Contains(ct, "application/json") {
		var body guestbookDeleteBody
		if err := c.ShouldBindJSON(&body); err == nil && body.IDs != nil {
			return normalizeGuestbookIDs(body.IDs)
		}
		return nil, false
	}
	raw := strings.TrimSpace(c.PostForm("ids"))
	// Go 的 Request.ParseForm 不解析 DELETE 的 form body，这里手动兜底读取一次。
	if raw == "" && c.Request.Body != nil {
		b, err := io.ReadAll(c.Request.Body)
		c.Request.Body = io.NopCloser(bytes.NewBuffer(b))
		if err == nil {
			if vals, perr := url.ParseQuery(string(b)); perr == nil {
				raw = strings.TrimSpace(vals.Get("ids"))
			}
		}
	}
	if raw == "" {
		return nil, false
	}
	parts := strings.Split(raw, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
		if err != nil || id <= 0 {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

func normalizeGuestbookIDs(v interface{}) ([]int64, bool) {
	var items []interface{}
	switch arr := v.(type) {
	case []interface{}:
		items = arr
	case []float64:
		for _, n := range arr {
			items = append(items, n)
		}
	default:
		return nil, false
	}
	out := make([]int64, 0, len(items))
	for _, item := range items {
		var s string
		switch x := item.(type) {
		case float64:
			if x != float64(int64(x)) {
				return nil, false
			}
			s = strconv.FormatInt(int64(x), 10)
		case string:
			s = strings.TrimSpace(x)
		default:
			return nil, false
		}
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
