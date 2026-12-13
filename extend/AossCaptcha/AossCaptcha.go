package AossCaptcha

import (
	"errors"
	"strings"

	"github.com/tobycroft/AossGoSdk"
	"github.com/tobycroft/Calc"
	"main.go/config/app_conf"
)

// AOSS V3 逐帧字符 GIF 验证码：答案只保存在 AOSS 服务端，本服务只持有 ident。
const (
	captchaExpire = 300
	captchaLength = 4
	captchaDelay  = 1200
)

func client() (*AossGoSdk.V3Captcha, error) {
	if strings.TrimSpace(app_conf.AossSecret) == "" {
		return nil, errors.New("AOSS_SECRET 未配置")
	}
	return AossGoSdk.NewV3Captcha(app_conf.AossSecret, ""), nil
}

// Create 创建一张单字符逐帧 GIF，返回业务侧唯一 ident 与可直接用于 img src 的 data URI。
func Create() (ident, image string, err error) {
	c, err := client()
	if err != nil {
		return "", "", err
	}
	ident = Calc.GenerateToken()
	data, err := c.GifCharacter(ident, AossGoSdk.V3CaptchaOptions{
		Config:   AossGoSdk.V3CaptchaConfig{Expire: captchaExpire, Length: captchaLength},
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
func Check(ident, code string) error {
	ident = strings.TrimSpace(ident)
	code = strings.TrimSpace(code)
	if ident == "" || code == "" {
		return errors.New("请填写验证码")
	}
	c, err := client()
	if err != nil {
		return err
	}
	return c.CheckInTime(ident, code, captchaExpire, AossGoSdk.V3CaptchaOptions{
		Config: AossGoSdk.V3CaptchaConfig{Expire: captchaExpire},
	})
}
