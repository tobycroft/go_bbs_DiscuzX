package ASMS

import (
	"errors"

	ConfEnv "main.go/tuuz/ConfEnv"
)

/*
 *
 * 请将本文件与文件夹放入TuuzGo的extend文件夹下
 *
 * 上面的token为API系统的标识符，用于区分项目
 * 配置读取：.env 的 ASMS_NAME / ASMS_TOKEN（conf.ini 非空值优先，兼容旧部署）
 *

 *
 */

func init() {
	_ready()
}

var name string
var token string

func _ready() {
	name = ConfEnv.Or("", "ASMS_NAME")
	token = ConfEnv.Or("", "ASMS_TOKEN")
}

func Sms_send(phone, quhao, text, ip any) error {
	// AossGoSdk v1.34.1 已移除 ASMS，本项目当前也未使用短信发送。
	return errors.New("短信接口已下线")
}

func Sms_single(phone any, quhao, text, ip any, code int64) error {
	if len(Api_find_in1(phone)) > 0 {
		return errors.New("你已经发送验证码，请稍后再次发送")
	}
	err := Sms_send(phone, quhao, text, ip)
	if err != nil {
		return err
	} else {
		if !Api_insert(phone, code) {
			return errors.New("验证码数据库插入失败")
		}
		return nil
	}
}

func Sms_verify_in10(phone, code any) error {
	data := Api_find_in10(phone, code)
	if len(data) > 0 {
		return nil
	} else {
		return errors.New("验证码出错")
	}
}

func Sms_verify_in5(phone, code any) error {
	data := Api_find_in10(phone, code)
	if len(data) > 0 {
		return nil
	} else {
		return errors.New("验证码出错")
	}
}
