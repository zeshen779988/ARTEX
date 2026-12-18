// background.go 实现「全局背景」:系统配置里上传一张图片,全站共用同一张壁纸。
//
// 图片存到数据目录的 branding/background.<ext>(只保留一份,重新上传即换图),
// GET 按文件 mtime 带版本参数下发(可长缓存);settings 接口返回 background_url,
// 前端全局组件据此给 <html> 打 data-app-background 并把图片铺到 body 背景上。
package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const globalBackgroundMax = 20 << 20 // 20MB

// backgroundExts 与上传允许的图片类型一一对应;.jpeg 统一落成 .jpg。
var backgroundExts = []string{".png", ".jpg", ".webp", ".gif"}

var backgroundExtByType = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// brandingDir 返回壁纸存放目录(data/branding);数据目录未知时返回空。
func (s *Server) brandingDir() string {
	if s.m == nil || s.m.dir == "" {
		return ""
	}
	return filepath.Join(s.m.dir, "branding")
}

// backgroundFile 定位当前壁纸文件(按扩展名顺序查找),返回路径与扩展名。
func (s *Server) backgroundFile() (string, string) {
	dir := s.brandingDir()
	if dir == "" {
		return "", ""
	}
	for _, ext := range backgroundExts {
		p := filepath.Join(dir, "background"+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, ext
		}
	}
	return "", ""
}

// globalBackgroundURL 返回带 mtime 版本参数的壁纸 URL;未设置返回空串。
func (s *Server) globalBackgroundURL() string {
	p, _ := s.backgroundFile()
	if p == "" {
		return ""
	}
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	return "/api/settings/background?v=" + strconv.FormatInt(st.ModTime().UnixNano(), 10)
}

// globalBackgroundUpdatedAt 返回壁纸最后更新时间(RFC3339);未设置返回空串。
func (s *Server) globalBackgroundUpdatedAt() string {
	p, _ := s.backgroundFile()
	if p == "" {
		return ""
	}
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	return st.ModTime().Format(time.RFC3339)
}

// getGlobalBackground 下发壁纸本体。URL 带版本参数,可放心长缓存。
func (s *Server) getGlobalBackground(w http.ResponseWriter, r *http.Request) {
	p, _ := s.backgroundFile()
	if p == "" {
		writeErr(w, 404, "尚未设置全局背景")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, p)
}

// uploadGlobalBackground 接收 multipart 字段 file,校验为图片后落盘替换旧壁纸。
func (s *Server) uploadGlobalBackground(w http.ResponseWriter, r *http.Request) {
	dir := s.brandingDir()
	if dir == "" {
		writeErr(w, 500, "数据目录不可用,无法保存背景")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, globalBackgroundMax+(1<<20))
	if err := r.ParseMultipartForm(globalBackgroundMax); err != nil {
		writeErr(w, 400, "读取上传失败(图片不能超过 20MB):"+err.Error())
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "缺少文件字段 file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(data) == 0 {
		writeErr(w, 400, "上传文件为空")
		return
	}
	if len(data) > globalBackgroundMax {
		writeErr(w, 413, "图片不能超过 20MB")
		return
	}
	contentType := http.DetectContentType(data)
	ext, ok := backgroundExtByType[contentType]
	if !ok {
		writeErr(w, 415, "仅支持 PNG / JPEG / WebP / GIF 图片")
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	tmp, err := os.CreateTemp(dir, ".background-*")
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		writeErr(w, 500, err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		writeErr(w, 500, err.Error())
		return
	}
	// Windows 上 os.Rename 覆盖已存在文件会失败,先清掉旧壁纸再落位。
	for _, e := range backgroundExts {
		_ = os.Remove(filepath.Join(dir, "background"+e))
	}
	if err := os.Rename(tmpName, filepath.Join(dir, "background"+ext)); err != nil {
		cleanup()
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"background_url": s.globalBackgroundURL(),
		"bytes":          len(data),
		"content_type":   contentType,
		"name":           header.Filename,
	})
}

// deleteGlobalBackground 移除全局壁纸(恢复系统默认纯色背景)。
func (s *Server) deleteGlobalBackground(w http.ResponseWriter, r *http.Request) {
	dir := s.brandingDir()
	removed := 0
	if dir != "" {
		for _, e := range backgroundExts {
			if err := os.Remove(filepath.Join(dir, "background"+e)); err == nil {
				removed++
			}
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "removed": removed})
}