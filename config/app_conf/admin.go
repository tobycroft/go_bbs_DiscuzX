package app_conf

import (
	"os"
	"strconv"
	"strings"
)

// AdminUIDS 是部署级超级管理员 uid 列表（逗号分隔），用于初始化第一个管理员。
// 之后的管理员也可以通过后台角色分配产生。
var AdminUIDS = parseAdminUIDS(os.Getenv("ADMIN_UIDS"))

func parseAdminUIDS(raw string) []int64 {
	out := []int64{}
	for _, part := range strings.Split(raw, ",") {
		uid, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && uid > 0 {
			out = append(out, uid)
		}
	}
	return out
}
