package controller

import (
	"bytes"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tobycroft/AossGoSdk"
	"main.go/common/BaseController"
	"main.go/common/BaseModel/CommonModel"
	"main.go/config/app_conf"
	"main.go/extend/AossTempUrl"
	"main.go/tuuz/RET"
)

func UploadController(route *gin.RouterGroup) {
	route.Use(BaseController.LoginedController())
	route.POST("/image", image)
}

// aossUploadResp AOSS 上传响应
type aossUploadResp struct {
	Code int             `json:"code"`
	Echo string          `json:"echo"`
	Data json.RawMessage `json:"data"`
}

// image 编辑器/头像图片上传：文件 → AOSS（hash 模式）→ bbs_upload 落库 → 返回临时地址
func image(c *gin.Context) {
	if app_conf.AossSecret == "" {
		RET.Fail(c, 500, nil, "AOSS 未配置（AOSS_SECRET）")
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		RET.Fail(c, 400, nil, "缺少文件")
		return
	}
	if fileHeader.Size > 10*1024*1024 {
		RET.Fail(c, 400, nil, "图片不能超过 10MB")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		RET.Fail(c, 400, nil, "文件读取失败")
		return
	}
	defer f.Close()
	buf, err := io.ReadAll(f)
	if err != nil {
		RET.Fail(c, 400, nil, "文件读取失败")
		return
	}

	hash := fmt.Sprintf("%x", md5.Sum(buf))
	bucket := app_conf.AossBucketImage
	if bucket == "" {
		bucket = "stb_forum"
	}

	remoteURL, err := aossUploadBytes(buf, fileHeader.Filename, bucket)
	if err != nil {
		RET.Fail(c, 500, nil, "上传失败: "+err.Error())
		return
	}

	uid := headerUid(c)
	_, _ = CommonModel.RawExec(
		"INSERT INTO bbs_upload (uid, aoss_hash, file_name, file_size, dateline) VALUES (?,?,?,?,NOW())",
		uid, hash, fileHeader.Filename, fileHeader.Size)

	tempURL := AossTempUrl.Get(hash)
	if tempURL == "" {
		RET.Fail(c, 500, nil, "临时地址签发失败，请重试")
		return
	}
	RET.Success(c, 0, map[string]interface{}{
		"url":    tempURL,
		"hash":   hash,
		"detail": remoteURL,
	}, nil)
}

// aossUploadBytes 走 hash 模式上传（参照 craw_stb 的 Upload 流程）
func aossUploadBytes(data []byte, fileName, bucket string) (string, error) {
	ft := AossGoSdk.NewV3File(app_conf.AossSecret, "")
	info, err := ft.GetUploadHashUrlWithBucket(bucket)
	if err != nil {
		return "", fmt.Errorf("获取上传地址失败: %w", err)
	}
	if info.UploadUrl == "" || info.Token == "" {
		return "", fmt.Errorf("AOSS 返回的上传地址为空")
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}

	target := info.UploadUrl
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	target += sep + "token=" + url.QueryEscape(info.Token)

	req, err := http.NewRequest(http.MethodPost, target, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("上传到 AOSS 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var ret aossUploadResp
	if err := json.Unmarshal(raw, &ret); err != nil {
		return "", fmt.Errorf("AOSS 响应格式异常")
	}
	if ret.Code != 0 {
		return "", fmt.Errorf("AOSS 上传失败: %s", ret.Echo)
	}
	// 解析 remote url
	var detail struct {
		Url string `json:"url"`
	}
	_ = json.Unmarshal(ret.Data, &detail)
	if detail.Url == "" {
		var arr []map[string]interface{}
		if json.Unmarshal(ret.Data, &arr) == nil && len(arr) > 0 {
			if u, ok := arr[0]["url"].(string); ok {
				detail.Url = u
			}
		}
	}
	return detail.Url, nil
}
