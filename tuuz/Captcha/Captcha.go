package Captcha

import (
	"github.com/afocus/captcha"
	"github.com/tobycroft/Calc"
	"image"
	"image/color"
	"log"
	"main.go/tuuz/Redis"
	"sync"
	"time"
)

var cap *captcha.Captcha

func Create(num int) (image.Image, string) {
	cap := captcha.New()
	cap.SetFont("comic.ttf")
	cap.SetSize(128, 64)
	cap.SetDisturbance(captcha.MEDIUM)
	cap.SetFrontColor(color.RGBA{255, 255, 255, 255})
	cap.SetBkgColor(color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 153, 0, 255})
	return cap.Create(num, captcha.NUM)
}

/*
验证码存储：优先 Redis（多实例共享），Redis 不可用时降级进程内存（单实例部署足够）。
初期不部署 Redis 也能跑，后期接 Redis 自动切换。
*/
func AutoCreate() (image.Image, string) {
	num := Calc.Rand(10000000, 99999999)
	img, err := ManualCreate(4, Calc.Int2String(num))
	if err != nil {
		log.Print(err)
	}
	return img, Calc.Int2String(num)
}

func ManualCreate(lon int, ident string) (image.Image, error) {
	img, str := Create(lon)
	err := Redis.String_set("__captcha__"+Calc.Md5(ident), str, 600*time.Second)
	if err != nil {
		// Redis 不可用：降级内存存储
		memStore(ident, str)
	}
	return img, err
}

func AutoVerify(ident string, cap_string string) bool {
	ret, err := Redis.String_get("__captcha__" + Calc.Md5(ident))
	if err != nil {
		// Redis 不可用：查内存
		if s, ok := memGet(ident); ok {
			return s == cap_string
		}
		return false
	} else {
		str := ret
		if str == cap_string {
			return true
		} else {
			return false
		}
	}
}

// ---- 内存兜底 ----

var memLock sync.Mutex
var memMap = map[string]memEntry{}

type memEntry struct {
	val    string
	expire time.Time
}

func memStore(ident, val string) {
	memLock.Lock()
	defer memLock.Unlock()
	memMap[Calc.Md5(ident)] = memEntry{val: val, expire: time.Now().Add(600 * time.Second)}
}

func memGet(ident string) (string, bool) {
	memLock.Lock()
	defer memLock.Unlock()
	e, ok := memMap[Calc.Md5(ident)]
	if !ok {
		return "", false
	}
	if time.Now().After(e.expire) {
		delete(memMap, Calc.Md5(ident))
		return "", false
	}
	return e.val, true
}
