package ocr

import "testing"

func TestNormalize(t *testing.T) {
	in := "  第一条   为保障   \n\n\n 煤矿安全  \r\n第二条 建立责任制 "
	got := Normalize(in)
	want := "第一条 为保障\n煤矿安全\n第二条 建立责任制"
	if got != want {
		t.Fatalf("Normalize = %q, want %q", got, want)
	}
}

func TestNormalizeTruncates(t *testing.T) {
	long := ""
	for i := 0; i < 2000; i++ {
		long += "安"
	}
	if n := len([]rune(Normalize(long))); n != 1200 {
		t.Fatalf("截断后长度 = %d, want 1200", n)
	}
}
