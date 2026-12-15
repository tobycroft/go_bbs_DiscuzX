package app_conf

import ConfEnv "main.go/tuuz/ConfEnv"

// AOSS V3 凭证（.env 的 AOSS_SECRET），用于：
// 1. 编辑器/头像图片上传（NewV3File）
// 2. 图片展示临时地址签发（GetTempUrl）
// 必须与采集端 craw_stb 的 conf.ini [crawler] aoss_secret 共用同一把凭证：
// 历史图片由 craw_stb 上传，换凭证会签不出 /file/ 临时地址（.env.example 已注明）。
var AossSecret = ConfEnv.Or("", "AOSS_SECRET")

// 图片所在 bucket（迁移数据在 stb_forum，新上传默认 stb_forum）
var AossBucketImage = ConfEnv.Or("", "AOSS_BUCKET_IMAGE")

// 用户头像所在 bucket（采集端按独立 bucket 上传，默认 stb_avatar）。
// 头像不能按图片 bucket 签发：AOSS 会因 bucket 不匹配返回 404，导致头像全空。
var AossBucketAvatar = ConfEnv.Or("stb_avatar", "AOSS_BUCKET_AVATAR")

// 临时地址有效期（秒），最长 604800；默认 24h
var AossTempUrlTTL = ConfEnv.Or("", "AOSS_TEMP_URL_TTL")
