package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseGuestbookIDsJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/admin/guestbook/messages", strings.NewReader(`{"ids":[1,"2",3]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	ids, ok := parseGuestbookIDs(c)
	if !ok || len(ids) != 3 || ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
		t.Fatalf("parseGuestbookIDs=(%v,%v)", ids, ok)
	}
}

func TestParseGuestbookIDsRejectsInjection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, body := range []string{
		`{"ids":["1) OR 1=1 --"]}`,
		`{"ids":[-1]}`,
		`{"ids":["abc"]}`,
		`{"ids":"1,2"}`,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodDelete, "/admin/guestbook/messages", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		if ids, ok := parseGuestbookIDs(c); ok {
			t.Errorf("恶意/非法 body %s 不应通过: ids=%v", body, ids)
		}
	}
}

func TestParseGuestbookIDsForm(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodDelete, "/admin/guestbook/messages", strings.NewReader("ids=5,6"))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ids, ok := parseGuestbookIDs(c)
	if !ok || len(ids) != 2 || ids[0] != 5 || ids[1] != 6 {
		t.Fatalf("parseGuestbookIDs form=(%v,%v)", ids, ok)
	}
}
