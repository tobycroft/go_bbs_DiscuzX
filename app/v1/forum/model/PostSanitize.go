package model

import (
	"strings"

	"github.com/yangyin5127/go-xss"
	"github.com/yangyin5127/go-xss/cssfilter"
)

// 服务端正文 HTML 白名单净化。
// 与前端 utils/sanitize.js 的 DOMPurify 白名单保持一致，作为前后端双重防护：
//  - 只保留富文本编辑器与历史镜像所需的标签和属性，事件属性一律剔除；
//  - 彻底移除 script/style/iframe/object/embed 等标签及其内容；
//  - href/src 仅允许安全协议；img/video/source 允许 aoss://<bucket>/<md5> 规范引用，
//    展示层再把它改签为临时地址；
//  - style 属性经 CssFilter 过滤，阻断 expression / javascript: 等危险 CSS。

var postHTMLWhiteList = map[string][]string{
	"p":          {"class", "style", "align"},
	"br":         {},
	"b":          {"class", "style"},
	"strong":     {"class", "style"},
	"i":          {"class", "style"},
	"em":         {"class", "style"},
	"u":          {"class", "style"},
	"s":          {"class", "style"},
	"blockquote": {"class", "style", "cite"},
	"pre":        {"class", "style"},
	"code":       {"class", "style"},
	"ul":         {"class", "style"},
	"ol":         {"class", "style"},
	"li":         {"class", "style"},
	"h1":         {"class", "style", "align"},
	"h2":         {"class", "style", "align"},
	"h3":         {"class", "style", "align"},
	"h4":         {"class", "style", "align"},
	"h5":         {"class", "style", "align"},
	"h6":         {"class", "style", "align"},
	"table":      {"class", "style", "width", "border", "align", "valign"},
	"thead":      {"class", "style", "align", "valign"},
	"tbody":      {"class", "style", "align", "valign"},
	"tr":         {"class", "style", "align", "valign"},
	"th":         {"class", "style", "width", "colspan", "rowspan", "align", "valign"},
	"td":         {"class", "style", "width", "colspan", "rowspan", "align", "valign"},
	"a":          {"href", "target", "rel", "title", "class", "style"},
	"img":        {"src", "alt", "title", "width", "height", "class", "style"},
	"span":       {"class", "style"},
	"div":        {"class", "style", "align"},
	"font":       {"color", "size", "face", "class", "style"},
	"video":      {"src", "controls", "autoplay", "loop", "preload", "width", "height", "class", "style"},
	"source":     {"src", "type"},
}

var postXSSOption = func() xss.XssOption {
	opt := xss.NewDefaultXssOption()
	opt.WhiteList = postHTMLWhiteList
	opt.StripBlankChar = true
	opt.StripIgnoreTagBody = []string{"script", "style", "iframe", "object", "embed", "svg", "math"}
	opt.EnableCssFilter = true
	opt.CssFilterOption = xss.NewCssFilterOption()
	opt.SafeAttrValue = safePostAttrValue
	return opt
}()

// SanitizePostHTML 净化用户提交的富文本正文，返回可直接入库的 HTML。
func SanitizePostHTML(raw string) string {
	if raw == "" {
		return ""
	}
	return xss.FilterXSS(raw, postXSSOption)
}

func safePostAttrValue(tag, name, value string, cssFilter *cssfilter.FilterCSS) string {
	value = xss.FriendlyAttrValue(value)
	switch name {
	case "href", "src":
		value = strings.TrimSpace(value)
		if !isSafePostURL(tag, name, value) {
			return ""
		}
	case "style":
		if cssFilter != nil {
			value = cssFilter.Process(value)
		}
	}
	return xss.EscapeAttrValue(value)
}

func isSafePostURL(tag, name, value string) bool {
	if value == "" || value == "#" {
		return true
	}
	// 控制字符/空白不可出现在 URL 中，防止 java\nscript: 之类绕过。
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	lower := strings.ToLower(value)
	if name == "src" && (tag == "img" || tag == "video" || tag == "source") && strings.HasPrefix(lower, "aoss://") {
		parts := strings.Split(strings.TrimPrefix(lower, "aoss://"), "/")
		return len(parts) == 2 && parts[0] != "" && len(parts[1]) == 32
	}
	if strings.HasPrefix(lower, "aoss://") {
		return false
	}
	// 协议相对 URL（//evil.com）视为外链协议，不允许。
	if strings.HasPrefix(value, "//") {
		return false
	}
	if strings.HasPrefix(lower, "#") || strings.HasPrefix(lower, "/") ||
		strings.HasPrefix(lower, "./") || strings.HasPrefix(lower, "../") ||
		strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "tel:") ||
		strings.HasPrefix(lower, "ftp://") {
		return true
	}
	return false
}
