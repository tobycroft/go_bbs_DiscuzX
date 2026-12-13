package BaseController

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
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
				// 还原 body，避免后续处理器的 ShouldBindJSON 读到 EOF。
				c.Request.Body = io.NopCloser(bytes.NewBuffer(body))
				var m map[string]interface{}
				if json.Unmarshal(body, &m) == nil {
					form := url.Values{}
					for k, v := range m {
						if v == nil {
							continue
						}
						// fmt 对大整数会输出科学计数法（如 2.0000005e+07），
						// 下游 strconv.ParseInt 会失败，这里按原始数字文本写入表单。
						switch n := v.(type) {
						case json.Number:
							form.Set(k, n.String())
						case float64:
							if n == math.Trunc(n) {
								form.Set(k, strconv.FormatInt(int64(n), 10))
							} else {
								form.Set(k, strconv.FormatFloat(n, 'f', -1, 64))
							}
						default:
							form.Set(k, fmt.Sprintf("%v", v))
						}
					}
					c.Request.PostForm = form
				}
			}
		}
		c.Next()
	}
}
