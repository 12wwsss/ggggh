package parser

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"coalrag/internal/ocr"
)

// Pdf 用 poppler 的 pdftotext 抽文本。
//
// 选择它而不是 LibreOffice：PDF 转 txt 走 Draw 常常丢段落、甚至直接失败；
// pdftotext 只做文本抽取，依赖也小（poppler-utils 约几 MB）。
// 服务器没有 pdftotext 时，Pick 会退回 LibreOffice；两者都没有才报错。
type Pdf struct{}

// Name 返回实现名。
func (p *Pdf) Name() string { return "pdftotext" }

var pdftotextCandidates = []string{
	"/usr/bin/pdftotext",
	"/usr/local/bin/pdftotext",
	`C:\Program Files\poppler\Library\bin\pdftotext.exe`,
	`C:\poppler\bin\pdftotext.exe`,
}

var pdftoppmCandidates = []string{
	"/usr/bin/pdftoppm",
	"/usr/local/bin/pdftoppm",
	`C:\Program Files\poppler\Library\bin\pdftoppm.exe`,
	`C:\poppler\bin\pdftoppm.exe`,
}

// pdftotextPath 返回 pdftotext 可执行文件路径，找不到返回空串。
func pdftotextPath() string {
	for _, p := range pdftotextCandidates {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("pdftotext"); err == nil {
		return p
	}
	return ""
}

// pdftoppmPath 返回 pdftoppm（PDF 转图片，OCR 回退用）。
func pdftoppmPath() string {
	for _, p := range pdftoppmCandidates {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("pdftoppm"); err == nil {
		return p
	}
	return ""
}

// pdftotextAvailable 供 Pick 判断能否解析 PDF。
func pdftotextAvailable() bool { return pdftotextPath() != "" }

// Parse 抽取 PDF 文本，按行切成块。
//
// 这里刻意保持“一行一块”：条款切分（parser.Split）需要看到每一行才能识别
// “第X条”边界并把折行并回上一条；如果在这里先按段落合并，条款号就只剩
// 首行能匹配，整份规程会退化成两三个大块。
//
// 扫描件没有文字层：pdftotext 抽不到东西时，用 pdftoppm 转图片再走 tesseract
// OCR（最多前 20 页），让老规程扫描件也能入库。
func (p *Pdf) Parse(ctx context.Context, path string) ([]Block, error) {
	bin := pdftotextPath()
	if bin == "" {
		return nil, fmt.Errorf("未找到 pdftotext（poppler-utils）")
	}
	cmd := exec.CommandContext(ctx, bin, "-enc", "UTF-8", "-nopgbrk", path, "-")
	out, err := cmd.Output()
	if err != nil {
		msg := ""
		if ee, ok := err.(*exec.ExitError); ok {
			msg = strings.TrimSpace(string(ee.Stderr))
		}
		return nil, fmt.Errorf("pdftotext 转换失败: %v: %s", err, msg)
	}
	text := string(out)
	blocks := textBlocks(text)
	if needOCR(text) {
		if ocrBlocks, err := ocrPDF(ctx, path); err == nil && len(ocrBlocks) > len(blocks) {
			return ocrBlocks, nil
		}
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("PDF 未解析出文本（可能是扫描件或图片版，需要 OCR）")
	}
	return blocks, nil
}

// needOCR 判断文字层是否少到需要 OCR（扫描件通常只有页眉页脚几个字）。
func needOCR(text string) bool {
	return len([]rune(strings.TrimSpace(text))) < 80
}

// ocrPDF 把前 20 页渲染成图片再 OCR，返回按行切好的块。
func ocrPDF(ctx context.Context, path string) ([]Block, error) {
	bin := pdftoppmPath()
	if bin == "" || !ocr.Available() {
		return nil, fmt.Errorf("未安装 pdftoppm 或 tesseract")
	}
	dir, err := os.MkdirTemp("", "pdfocr-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	prefix := filepath.Join(dir, "page")
	cmd := exec.CommandContext(ctx, bin, "-r", "150", "-png", "-f", "1", "-l", "20", path, prefix)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("pdftoppm 转图片失败: %v: %s", err, strings.TrimSpace(string(out)))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".png") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var lines []string
	for _, name := range names {
		txt, err := ocr.Text(ctx, filepath.Join(dir, name))
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(txt, "\n") {
			if t := strings.TrimSpace(ln); t != "" {
				lines = append(lines, t)
			}
		}
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("OCR 未识别出文字")
	}
	return textBlocks(strings.Join(lines, "\n")), nil
}

// textBlocks 把纯文本按行切块，去掉空行与分页符。
func textBlocks(text string) []Block {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\f", "\n")

	lines := strings.Split(text, "\n")
	blocks := make([]Block, 0, len(lines))
	for _, ln := range lines {
		if t := strings.TrimSpace(ln); t != "" {
			blocks = append(blocks, Block{Text: t})
		}
	}
	return blocks
}
