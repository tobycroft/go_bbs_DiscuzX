package ForumStatus

import (
	"strings"

	"main.go/common/BaseModel/SystemParamModel"
)

// 论坛开闭状态持久化在 system_param，AdminUIDS 之外的用户一律只读。
// 读取走 SystemParamModel 的缓存快照（Redis 优先），写入只走 Api_set_val，
// 写后缓存立即失效，多实例间无需进程内短缓存等待过期。
const Key = "forum_closed"

// Closed 读取论坛是否已关闭。
func Closed() bool {
	return strings.TrimSpace(SystemParamModel.Api_KV()[Key]) == "1"
}

// Set 写入论坛开闭状态。
func Set(closed bool) error {
	val := "0"
	if closed {
		val = "1"
	}
	return SystemParamModel.Api_set_val(Key, val)
}
