package SystemParamModel

import (
	"strings"

	"github.com/tobycroft/gorose-pro"
	"main.go/common/BaseModel/CommonModel"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz"
	"main.go/tuuz/Log"
)

const Table = "system_param"

func Api_find_val(key interface{}) interface{} {
	db := tuuz.Db().Table(Table)
	where := map[string]interface{}{
		"key": key,
	}
	db.Where(where)
	ret, err := db.Value("val")
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		return ret
	}
}

func Api_KV() map[string]string {
	db := tuuz.Db().Table(Table)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		arr := map[string]string{}
		for _, data := range ret {
			arr[data["key"].(string)] = data["val"].(string)
		}
		return arr
	}
}

func Api_select() []gorose.Data {
	db := tuuz.Db().Table(Table)
	ret, err := db.Get()
	if err != nil {
		Log.DBrrsql(err, db, tuuz.FUNCTION_ALL())
		return nil
	} else {
		return ret
	}
}

// 首页看板四类数量配置键，后台接口与看板接口共用，避免各处硬编码漂移。
const (
	DashboardKeyImage   = "dashboard_image_count"
	DashboardKeyThreads = "dashboard_latest_threads_count"
	DashboardKeyReplies = "dashboard_latest_replies_count"
	DashboardKeyHot     = "dashboard_hot_topics_count"

	// SiteKeyName / SiteKeyLogo / SiteKeyLogoHash / SiteKeyFooter 站点名称、Logo 与页脚。
	SiteKeyName     = "site_name"
	SiteKeyLogo     = "site_logo"
	SiteKeyLogoHash = "site_logo_hash"
	SiteKeyFooter   = "site_footer"
)

const (
	DefaultSiteName   = "DiscuzX 社区"
	DefaultSiteLogo   = ""
	DefaultSiteFooter = ""
)

// SiteSettings 读取站点名称、Logo 与页脚；Logo 存 AOSS hash 时按 hash 现签临时地址。
func SiteSettings() map[string]string {
	kv := Api_KV()
	name := kv[SiteKeyName]
	if name == "" {
		name = DefaultSiteName
	}
	logo := kv[SiteKeyLogo]
	logoHash := strings.ToLower(strings.TrimSpace(kv[SiteKeyLogoHash]))
	if logoHash != "" {
		if signed := AossTempUrl.Get(logoHash); signed != "" {
			logo = signed
		}
	}
	return map[string]string{
		"site_name":      name,
		"site_logo":      logo,
		"site_logo_hash": logoHash,
		"site_footer":    kv[SiteKeyFooter],
	}
}

// Api_set_val 按主键 key 写入/更新 KV 参数（upsert）。
func Api_set_val(key string, val string) error {
	_, err := CommonModel.RawExec(
		"INSERT INTO "+Table+" (`key`, `val`, `updated_at`) VALUES (?, ?, NOW()) ON DUPLICATE KEY UPDATE `val` = VALUES(`val`), `updated_at` = NOW()",
		key, val,
	)
	return err
}
