// Package ocr 把图片里的文字抽出来，作为看图问答的补充检索词。
// 只做 OCR，不做图像理解；模型不可用或没装 OCR 时返回空串，不影响主流程。
package ocr

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

var candidates = []string{
	"/usr/bin/tesseract",
	"/usr/local/bin/tesseract",
	`C:\Program Files\Tesseract-OCR\tesseract.exe`,
	`C:\Program Files (x86)\Tesseract-OCR\tesseract.exe`,
}

func binary() string {
	for _, p := range candidates {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("tesseract"); err == nil {
		return p
	}
	return ""
}

// Available 判断本机有没有可用的 tesseract。
func Available() bool { return binary() != "" }

// Text 识别图片中的文字，最多返回 1200 个字符。
func Text(ctx context.Context, path string) (string, error) {
	bin := binary()
	if bin == "" {
		return "", fmt.Errorf("未安装 tesseract")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// chi_sim 中文 + eng 英文数字；--psm 6 适合牌板/截图这类成块文字
	cmd := exec.CommandContext(ctx, bin, path, "stdout", "-l", "chi_sim+eng", "--psm", "6")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("tesseract 失败: %s", strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("tesseract 失败: %w", err)
	}
	return Normalize(string(out)), nil
}

// Normalize 清理 OCR 结果：去多余空白、压空行、截断。
func Normalize(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	kept := make([]string, 0, len(lines))
	for _, ln := range lines {
		ln = strings.Join(strings.Fields(ln), " ")
		if ln != "" {
			kept = append(kept, ln)
		}
	}
	out := strings.Join(kept, "\n")
	if utf8.RuneCountInString(out) > 1200 {
		r := []rune(out)
		out = string(r[:1200])
	}
	return out
}
