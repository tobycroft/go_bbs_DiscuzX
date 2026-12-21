package model

import "testing"

func TestStatText(t *testing.T) {
	if got := statText(nil); got != "" {
		t.Fatalf("nil = %q, want empty", got)
	}
	if got := statText("hello"); got != "hello" {
		t.Fatalf("string = %q, want hello", got)
	}
	if got := statText([]byte("标题")); got != "标题" {
		t.Fatalf("[]byte = %q, want 标题", got)
	}
	if got := statText(12345); got != "12345" {
		t.Fatalf("int = %q, want 12345", got)
	}
}
