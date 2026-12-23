package model

import (
	"strings"

	"main.go/common/BaseModel/CommonModel"
)

// 版主可手工指定的帖子图标（前端按 key 渲染对应图标）；空字符串表示自动：
// 特殊主题类型（如投票）优先显示类型图标，其余按已读/未读显示默认图标。
var threadIconPresets = map[string]bool{
	"poll":     true,
	"star":     true,
	"flame":    true,
	"alert":    true,
	"question": true,
	"idea":     true,
	"book":     true,
	"image":    true,
	"music":    true,
	"game":     true,
	"heart":    true,
}

// IsValidThreadIcon 校验图标 key；空字符串表示恢复自动图标。
func IsValidThreadIcon(icon string) bool {
	icon = strings.TrimSpace(icon)
	if icon == "" {
		return true
	}
	return threadIconPresets[icon]
}

// SetThreadIcon 设置主题图标（仅版主/管理员可调用，权限由控制器校验）。
func SetThreadIcon(tid int64, icon string) bool {
	if tid <= 0 {
		return false
	}
	icon = strings.TrimSpace(icon)
	if !IsValidThreadIcon(icon) {
		return false
	}
	_, err := CommonModel.RawExec("UPDATE "+threadTable+" SET icon = ?, updated_at = NOW() WHERE tid = ?", icon, tid)
	if err != nil {
		return false
	}
	InvalidateThread(tid)
	return true
}
