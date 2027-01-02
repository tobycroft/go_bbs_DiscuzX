package model

import "strconv"

// FilterDashboardRows 按当前用户权限过滤共享看板缓存行。
// 看板缓存不区分用户，必须在读路径按 Viewer 裁剪，避免未登录或低等级用户
// 通过首页看板看到受限版块的标题、作者、时间与图片临时地址。
// 缓存行通常不含审核/阅读等级字段，CanViewThread/CanReadThread 此时默认放行，
// 仅按版块访问门槛过滤；若行内带了这些字段则一并校验。
func FilterDashboardRows(viewer *Viewer, rows []map[string]interface{}) []map[string]interface{} {
	if viewer == nil {
		viewer = NewViewer(0)
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, row := range rows {
		fid, ok := ToInt64Export(row["fid"])
		if !ok || fid <= 0 {
			continue
		}
		if _, allowed := viewer.CanAccess(fid); !allowed {
			continue
		}
		if !viewer.CanViewThread(row) || !viewer.CanReadThread(row) {
			continue
		}
		out = append(out, row)
	}
	return out
}

// FilterForumLatestPosts 按当前用户权限过滤全站板块最新帖摘要。
func FilterForumLatestPosts(viewer *Viewer, posts map[string]ForumLatestPost) map[string]ForumLatestPost {
	if viewer == nil {
		viewer = NewViewer(0)
	}
	out := make(map[string]ForumLatestPost, len(posts))
	for key, post := range posts {
		fid := post.FID
		if fid <= 0 {
			if n, err := strconv.ParseInt(key, 10, 64); err == nil {
				fid = n
			}
		}
		if _, allowed := viewer.CanAccess(fid); !allowed {
			continue
		}
		out[key] = post
	}
	return out
}
