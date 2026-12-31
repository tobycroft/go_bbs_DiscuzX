package model

import (
	"strings"
	"testing"
)

func TestSanitizeGuestbookInputXSS(t *testing.T) {
	cases := []struct {
		contact string
		content string
	}{
		{"<script>alert(1)</script>", `<img src=x onerror="alert(1)">你好`},
		{"a<b>c", "<svg/onload=alert(1)>正常内容"},
		{"x\x00y", "<iframe src=javascript:alert(1)></iframe>正常留言"},
	}
	for _, tc := range cases {
		contact, content, ok := SanitizeGuestbookInput(tc.contact, tc.content)
		if !ok {
			t.Fatalf("合法留言被拒绝: content=%q", tc.content)
		}
		if strings.Contains(contact, "<") || strings.Contains(content, "<") || strings.Contains(content, ">") {
			t.Errorf("清洗后仍含 HTML 尖括号: contact=%q content=%q", contact, content)
		}
		if strings.Contains(content, "\x00") {
			t.Errorf("清洗后仍含 NUL: %q", content)
		}
	}
}

func TestSanitizeGuestbookInputLength(t *testing.T) {
	contact, content, ok := SanitizeGuestbookInput(strings.Repeat("联", 100), strings.Repeat("留", 3000))
	if !ok {
		t.Fatal("应接受非空内容")
	}
	if got := len([]rune(contact)); got != GuestbookMaxContact {
		t.Errorf("contact runes=%d, want %d", got, GuestbookMaxContact)
	}
	if got := len([]rune(content)); got != GuestbookMaxContent {
		t.Errorf("content runes=%d, want %d", got, GuestbookMaxContent)
	}
	if _, _, ok := SanitizeGuestbookInput("", "   <script></script>  "); ok {
		t.Error("剥离标签后为空的留言应被拒绝")
	}
}

func TestSanitizeGuestbookInputSqlInjectionStaysLiteral(t *testing.T) {
	raw := "'; DROP TABLE bbs_guestbook_message; --"
	contact, content, ok := SanitizeGuestbookInput("test@example.com", raw)
	if !ok {
		t.Fatal("SQL 注入样式文本应作为普通留言参数化保存")
	}
	if contact != "test@example.com" || !strings.Contains(content, "DROP TABLE") {
		t.Errorf("输入被异常改写: contact=%q content=%q", contact, content)
	}
	if strings.Contains(content, "'") {
		t.Errorf("单引号应被实体转义: %q", content)
	}
}

func TestGuestbookLikeEscape(t *testing.T) {
	if got := guestbookLikeEscape.Replace("a_b%c!d"); got != "a!_b!%c!!d" {
		t.Errorf("LIKE 转义=%q", got)
	}
}

func TestSanitizeIP(t *testing.T) {
	if got := SanitizeIP("  203.0.113.1\x00 "); got != "203.0.113.1" {
		t.Errorf("SanitizeIP=%q", got)
	}
	if got := len([]rune(SanitizeIP(strings.Repeat("a", 200)))); got != GuestbookMaxIP {
		t.Errorf("IP 长度=%d, want %d", got, GuestbookMaxIP)
	}
}
