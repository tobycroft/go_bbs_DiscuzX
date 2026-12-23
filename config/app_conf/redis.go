package app_conf

import (
	"time"
)

var Redicon_address = ""
var Redicon_port = "6379"

const Redicon_proto = "tcp"

var Redicon_username = ""
var Redicon_password = ""

const Redicon_poolsize = 20
const Redicon_MinIdleConn = 10

var Redicon_on = false

// Redicon_timeout_dial 连接超时，可通过 ThinkPHP 兼容的 REDIS_TIMEOUT（秒）覆盖。
// 默认取较短值：Redis 不可达时尽快失败并让 Cache 层进入降级，避免请求被网络黑洞拖慢。
var Redicon_timeout_dial = 1 * time.Second

const Recion_timeout_read = 2 * time.Second
const Recion_timeout_write = 2 * time.Second
const Recion_timeout_pool = 2 * time.Second

var Recion_db = 0
