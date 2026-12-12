package controller

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	authmodel "main.go/app/v1/auth/model"
	forummodel "main.go/app/v1/forum/model"
	"main.go/common/BaseController"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz/Input"
	"main.go/tuuz/RET"
)

// ThreadWriteController 写操作路由（挂 LoginedController 的组调用）
func ThreadWriteController(route *gin.RouterGroup) {
	route.Use(BaseController.LoginedController())

	route.POST("", create)
	route.POST("/:tid/reply", reply)
	route.PUT("/:tid/displayorder", stick)
	route.PUT("/:tid/digest", digest)
	route.DELETE("/:tid", remove)
}

func currentUser(c *gin.Context) (int64, string, bool) {
	uidStr := c.GetHeader("uid")
	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || uid <= 0 {
		RET.Fail(c, -1, "Auth_fail", "未登录")
		return 0, "", false
	}
	user := authmodel.Api_find(uid)
	if user == nil {
		RET.Fail(c, -1, "Auth_fail", "用户不存在")
		return 0, "", false
	}
	name, _ := user["username"].(string)
	return uid, name, true
}

// create 发表主题
func create(c *gin.Context) {
	uid, uname, ok := currentUser(c)
	if !ok {
		return
	}
	fid, ok := Input.Post("fid", c, false)
	if !ok {
		return
	}
	title, ok := Input.Post("title", c, false)
	if !ok {
		return
	}
	contentHTML, ok := Input.Post("content_html", c, false)
	if !ok {
		return
	}
	f, e := strconv.ParseInt(InputToStr(fid), 10, 64)
	if e != nil || f <= 0 {
		RET.Fail(c, 400, nil, "fid 参数错误")
		return
	}
	titleStr := strings.TrimSpace(InputToStr(title))
	if titleStr == "" || len(titleStr) > 90 {
		RET.Fail(c, 400, nil, "标题不能为空且不超过 90 字")
		return
	}
	htmlStr := AossTempUrl.Canonicalize(InputToStr(contentHTML))
	if len(htmlStr) > 300000 {
		RET.Fail(c, 400, nil, "正文过长")
		return
	}
	typeid, _ := strconv.ParseInt(c.PostForm("typeid"), 10, 64)
	typeName := ""

	tid, err2 := forummodel.Tx_create_thread(uid, uname, f, typeid, typeName, titleStr, htmlStr, stripTags(htmlStr))
	if err2 != nil {
		RET.Fail(c, 500, nil, "发布失败: "+err2.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{"tid": tid}, "发布成功")
}

// reply 回帖
func reply(c *gin.Context) {
	uid, uname, ok := currentUser(c)
	if !ok {
		return
	}
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil || tid <= 0 {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	contentHTML, ok := Input.Post("content_html", c, false)
	if !ok {
		return
	}
	htmlStr := AossTempUrl.Canonicalize(InputToStr(contentHTML))
	if len(stripTags(htmlStr)) < 1 && !strings.Contains(htmlStr, "<img") {
		RET.Fail(c, 400, nil, "回复内容不能为空")
		return
	}
	if thread := forummodel.Api_find_thread(tid); thread == nil {
		RET.Fail(c, 404, nil, "主题不存在")
		return
	}
	quotePid, _ := strconv.ParseInt(c.PostForm("quote_pid"), 10, 64)
	pid, err2 := forummodel.Tx_reply(tid, uid, uname, "", htmlStr, stripTags(htmlStr), quotePid, 0)
	if err2 != nil {
		RET.Fail(c, 500, nil, "回复失败: "+err2.Error())
		return
	}
	RET.Success(c, 0, map[string]interface{}{"pid": pid}, "回复成功")
}

// stick 置顶（版主权限：v1 简化为登录即可，后续接权限组）
func stick(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	l, e := strconv.Atoi(c.PostForm("level"))
	if e != nil || l < 0 || l > 3 {
		RET.Fail(c, 400, nil, "level 参数错误")
		return
	}
	if forummodel.Api_set_displayorder(tid, l) {
		RET.Success(c, 0, nil, "已更新置顶")
	} else {
		RET.Fail(c, 500, nil, "操作失败")
	}
}

// digest 精华
func digest(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	l, e := strconv.Atoi(c.PostForm("level"))
	if e != nil || l < 0 || l > 3 {
		RET.Fail(c, 400, nil, "level 参数错误")
		return
	}
	if forummodel.Api_set_digest(tid, l) {
		RET.Success(c, 0, nil, "已更新精华")
	} else {
		RET.Fail(c, 500, nil, "操作失败")
	}
}

// remove 删帖（软删：displayorder 置 -1 仅版主可见，v1 简化为隐藏标记）
func remove(c *gin.Context) {
	tid, err := strconv.ParseInt(c.Param("tid"), 10, 64)
	if err != nil {
		RET.Fail(c, 400, nil, "tid 参数错误")
		return
	}
	if forummodel.Api_set_displayorder(tid, -1) {
		RET.Success(c, 0, nil, "已删除")
	} else {
		RET.Fail(c, 500, nil, "操作失败")
	}
}

func toInt(v interface{}) int64 {
	n, _ := strconv.ParseInt(InputToStr(v), 10, 64)
	return n
}

// InputToStr 任意输入转字符串（数字/字符串）
func InputToStr(v interface{}) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return strings.TrimSpace(strings.Trim(strings.Trim(strings.TrimSpace(x.(string)), "\n"), ""))
	}
}

func stripTags(html string) string {
	var out []rune
	inTag := false
	for _, r := range html {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag && r != '\n' && r != ' ' && r != '\t' && r != 160 {
			out = append(out, r)
		}
	}
	return string(out)
}
