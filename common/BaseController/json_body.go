package BaseController

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// JSONBodyToForm 中间件：把 application/json 请求体解析后注入 Request.PostForm，
// 使 gin 的 PostForm / Input.Post 系列对 JSON 请求同样生效（前端 axios 默认发 JSON）。
func JSONBodyToForm() gin.HandlerFunc {
	return func(c *gin.Context) {
		ct := c.Request.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "application/json") && c.Request.Body != nil &&
			c.Request.Method != "GET" && c.Request.Method != "HEAD" {
			body, err := io.ReadAll(c.Request.Body)
			if err == nil && len(body) > 0 {
				var m map[string]interface{}
				if json.Unmarshal(body, &m) == nil {
					form := url.Values{}
					for k, v := range m {
						if v == nil {
							continue
						}
						form.Set(k, fmt.Sprintf("%v", v))
					}
					c.Request.PostForm = form
				}
			}
		}
		c.Next()
	}
}
