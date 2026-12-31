package model

import (
	"strings"
	"testing"
)

func TestSanitizePostHTML(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		forbidden []string
		want      []string
	}{
		{
			name:      "script tag and body removed",
			input:     `<p>hello</p><script>alert(1)</script><p>world</p>`,
			forbidden: []string{"<script", "alert(1)"},
			want:      []string{"<p>hello</p>", "<p>world</p>"},
		},
		{
			name:      "event handler stripped",
			input:     `<img src="https://image.tuuz.cc:433/attachment/stb_forum/` + strings.Repeat("a", 32) + `.jpg" onerror="alert(1)" alt="pic">`,
			forbidden: []string{"onerror", "alert(1)"},
			want:      []string{"alt=\"pic\""},
		},
		{
			name:      "javascript href stripped",
			input:     `<a href="javascript:alert(1)" onclick="alert(2)" target="_blank">click</a>`,
			forbidden: []string{"javascript:", "onclick", "alert("},
			want:      []string{"target=\"_blank\"", "click"},
		},
		{
			name:      "aoss canonical ref preserved",
			input:     `<img src="aoss://stb_forum/` + strings.Repeat("b", 32) + `">`,
			forbidden: []string{"onload"},
			want:      []string{`src="aoss://stb_forum/` + strings.Repeat("b", 32) + `"`},
		},
		{
			name:      "iframe and svg removed",
			input:     `<iframe src="https://evil.example">x</iframe><svg onload="alert(1)"><script>alert(2)</script></svg><p>ok</p>`,
			forbidden: []string{"<iframe", "<svg", "onload", "alert("},
			want:      []string{"<p>ok</p>"},
		},
		{
			name:      "style expression filtered",
			input:     `<p style="color:red;background:url(javascript:alert(1))">text</p>`,
			forbidden: []string{"javascript:", "alert("},
			want:      []string{"color:red"},
		},
		{
			name:      "normal rich html kept",
			input:     `<p><strong>标题</strong> <a href="https://example.com" rel="nofollow">链接</a></p><blockquote>引用</blockquote>`,
			forbidden: []string{"onerror"},
			want:      []string{"<strong>标题</strong>", `href="https://example.com"`, "<blockquote>引用</blockquote>"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizePostHTML(tc.input)
			for _, bad := range tc.forbidden {
				if strings.Contains(got, bad) {
					t.Errorf("未清除危险内容 %q: %s", bad, got)
				}
			}
			for _, good := range tc.want {
				if !strings.Contains(got, good) {
					t.Errorf("缺少预期内容 %q: %s", good, got)
				}
			}
		})
	}
}
