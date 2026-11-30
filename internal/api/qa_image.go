package api

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"coalrag/internal/ocr"
)

// uploadPath 把前端传来的 /uploads/xxx 解析成磁盘路径，并挡住路径穿越。
// 只允许访问 storage/uploads 下的文件，避免把任意本地文件喂给 OCR。
func (s *Server) uploadPath(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || s.Cfg.StorageDir == "" {
		return "", false
	}
	i := strings.Index(raw, "/uploads/")
	if i < 0 {
		return "", false
	}
	rest := raw[i+len("/uploads/"):]
	if j := strings.IndexAny(rest, "?#"); j >= 0 {
		rest = rest[:j]
	}
	name := filepath.Base(rest)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") {
		return "", false
	}
	p := filepath.Join(s.Cfg.StorageDir, "uploads", name)
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return "", false
	}
	return p, true
}

// ocrImageText 识别问答图片里的文字；没图、没装 OCR、识别失败都返回空串，
// 不阻断问答（用户描述仍然是主检索词）。
func (s *Server) ocrImageText(c *gin.Context, image string) string {
	p, ok := s.uploadPath(image)
	if !ok {
		return ""
	}
	if !ocr.Available() {
		s.Log.Warn("未安装 tesseract，跳过图片 OCR")
		return ""
	}
	text, err := ocr.Text(c.Request.Context(), p)
	if err != nil {
		s.Log.Warn("图片 OCR 失败", "err", err)
		return ""
	}
	return text
}

// firstNonEmpty 返回第一个非空字符串。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
