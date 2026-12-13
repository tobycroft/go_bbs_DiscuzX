package AossCaptcha

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tobycroft/AossGoSdk"
	"github.com/tobycroft/Calc"
	"main.go/config/app_conf"
)

// AOSS V3 逐帧单字符 GIF 验证码：答案只保存在 AOSS 服务端，本服务只持有 ident。
const (
	captchaExpire = 300
	captchaLength = 4
	captchaDelay  = 1200

	// SDK 未导出 baseUrl，这里与 AossGoSdk v1.34.1 的默认值保持一致。
	verifyURL = "https://upload.tuuz.cc:433/v3/captcha/verify"
)

func client() (*AossGoSdk.V3Captcha, error) {
	secret := strings.TrimSpace(app_conf.AossSecret)
	if secret == "" {
		return nil, errors.New("AOSS_SECRET 未配置")
	}
	return AossGoSdk.NewV3Captcha(secret, ""), nil
}

// Create 创建一张逐帧单字符 GIF（共 4 帧，每帧 1 个字符），返回业务侧唯一 ident 与可直接用于 img src 的 data URI。
func Create() (ident, image string, err error) {
	c, err := client()
	if err != nil {
		return "", "", err
	}
	ident = Calc.GenerateToken()
	data, err := c.GifCharacter(ident, AossGoSdk.V3CaptchaOptions{
		Config:   AossGoSdk.V3CaptchaConfig{Length: captchaLength, Expire: captchaExpire},
		CodeType: "number",
		DelayMS:  captchaDelay,
	})
	if err != nil {
		return "", "", err
	}
	if data.Image == "" {
		return "", "", errors.New("AOSS 未返回验证码图片")
	}
	return ident, data.Image, nil
}

// Check 校验用户输入的验证码；ident 或答案缺失时直接拒绝。
// 直接解析 AOSS 原始响应：成功时 data 可能是空数组，SDK 的强类型解析会误报失败。
func Check(ident, code string) error {
	ident = strings.TrimSpace(ident)
	code = strings.TrimSpace(code)
	if ident == "" || code == "" {
		return errors.New("请填写验证码")
	}
	secret := strings.TrimSpace(app_conf.AossSecret)
	if secret == "" {
		return errors.New("AOSS_SECRET 未配置")
	}

	form := url.Values{}
	form.Set("ident", ident)
	form.Set("type", "text")
	form.Set("config", "{\"expire\":"+strconv.Itoa(captchaExpire)+"}")
	form.Set("second", strconv.Itoa(captchaExpire))
	form.Set("code", code)

	req, err := http.NewRequest(http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	for k, v := range AossGoSdk.V3AuthHeaders(secret) {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	var ret map[string]interface{}
	if err := json.Unmarshal(body, &ret); err != nil {
		return errors.New("验证码校验响应解析失败")
	}
	retCode, _ := ret["code"].(float64)
	echo, _ := ret["echo"].(string)
	if resp.StatusCode != http.StatusOK || int(retCode) != 0 {
		if echo != "" {
			return errors.New(echo)
		}
		return errors.New("验证码错误")
	}
	return nil
}
