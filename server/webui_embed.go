//go:build embedui

package server

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// webuiDist holds the statically-exported frontend (built with
// `cd web && npm run build:static`, then copied into server/webui/dist). Compiled
// into the binary only when building with `-tags embedui`. The `all:` prefix is
// required so Next's `_next/` asset dir (leading underscore) is included.
//
//go:embed all:webui/dist
var webuiDist embed.FS

var (
	webuiRootOnce sync.Once
	webuiRootFS   fs.FS
	webuiGZOnce   sync.Once
	webuiGZ       map[string][]byte
)

func webuiRoot() fs.FS {
	webuiRootOnce.Do(func() {
		r, err := fs.Sub(webuiDist, "webui/dist")
		if err != nil {
			panic(err)
		}
		webuiRootFS = r
	})
	return webuiRootFS
}

// webuiGzipAssets pre-compresses the compressible static assets once (embedded
// files never change). Previously every chunk was served raw — the largest JS
// was 1.4MB and the global CSS 292KB over the wire, which dominates first load
// on LAN/mobile. gzip turns those into ~1/3 with zero build-system changes.
func webuiGzipAssets() map[string][]byte {
	webuiGZOnce.Do(func() {
		start := time.Now()
		gz := map[string][]byte{}
		root := webuiRoot()
		_ = fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !compressibleAsset(p) {
				return nil
			}
			data, rerr := fs.ReadFile(root, p)
			if rerr != nil || len(data) < 1024 {
				return nil
			}
			var buf bytes.Buffer
			buf.Grow(len(data) / 4)
			zw, zerr := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			if zerr != nil {
				return nil
			}
			if _, werr := zw.Write(data); werr != nil || zw.Close() != nil {
				return nil
			}
			if buf.Len() < len(data) {
				gz[p] = buf.Bytes()
			}
			return nil
		})
		webuiGZ = gz
		log.Printf("[webui] 静态资源预压缩: %d 个文件，耗时 %v", len(gz), time.Since(start).Round(time.Millisecond))
	})
	return webuiGZ
}

func compressibleAsset(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".js", ".css", ".html", ".svg", ".txt", ".json", ".ico", ".map", ".xml":
		return true
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]), "gzip") {
			return true
		}
	}
	return false
}

// webuiHandler serves the embedded SPA. Public (no JWT) — auth is enforced
// client-side and on /api. Serves the exported per-route index.html files and
// falls back to index.html so client-side routing still resolves unknown paths.
func (s *Server) webuiHandler() http.Handler {
	root := webuiRoot()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			// 静态导出下根路由的服务端 redirect() 不会执行（导出产物是一个错误壳），
			// 这里补一个等价分流。免登录模式下直接进主界面（客户端守卫会放行），
			// 否则按 localStorage 里的 token 决定进主界面还是登录页。
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(rootBootstrapHTML(noAuthEnabled())))
			return
		}
		// 1) exact file (assets: _next/*, favicon.ico, ...)
		// 2) route dir → <p>/index.html (trailingSlash export)
		// 3) <p>.html
		// 4) SPA 兜底 → index.html（交给客户端路由）
		for _, cand := range []string{p, p + "/index.html", p + ".html"} {
			if serveFileIfExists(w, r, root, cand) {
				return
			}
		}
		// SPA 兜底：同样当 HTML 处理，不能走 ServeFileFS 的默认头。
		setAssetCacheHeaders(w, "index.html")
		http.ServeFileFS(w, r, root, "index.html")
	})
}

// setAssetCacheHeaders 给内嵌资源补缓存头。
//
// 内嵌 fs 没有 modtime，http.ServeFileFS 因此既不发 Last-Modified 也不发 ETag，
// 浏览器只能按启发式规则长期缓存 HTML —— 后果是换了前端、重启了后端，用户看到的
// 还是旧页面。所以：
//   - HTML 一律 no-cache（允许存，但每次必须回源校验），保证改版即刻可见；
//   - _next/static 下的文件名带内容哈希，可以 immutable 长缓存，省带宽。
func setAssetCacheHeaders(w http.ResponseWriter, name string) {
	switch {
	case strings.HasSuffix(name, ".html"):
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	case strings.HasPrefix(name, "_next/static/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		w.Header().Set("Cache-Control", "no-cache")
	}
}

// rootBootstrapHTML 是根路径的分流页：静态导出无法执行服务端 redirect，
// 由浏览器读 localStorage 里的 token 决定去主界面还是登录页。
// noAuth 为 true 时（后端 ARTEX_NO_AUTH 生效）直接进主界面，不闪登录页。
func rootBootstrapHTML(noAuth bool) string {
	const head = `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">` +
		`<meta name="viewport" content="width=device-width,initial-scale=1"><title>ARTEX</title>` +
		`<style>html,body{height:100%;margin:0;background:#0a0a0a;color:#a1a1aa;` +
		`font:14px/1.6 system-ui,-apple-system,"Segoe UI",sans-serif;display:flex;` +
		`align-items:center;justify-content:center}</style></head><body><div>正在进入控制台…</div><script>`
	if noAuth {
		return head + `location.replace("/function/tasks")</script></body></html>`
	}
	return head + `(function(){var t=null;try{t=localStorage.getItem("artex_token")}catch(e){}` +
		`location.replace(t?"/function/tasks":"/login")})()</script></body></html>`
}

// serveFileIfExists serves name from fsys when it exists as a regular file.
// Text assets are served from the pre-compressed cache when the client accepts
// gzip; everything else falls through to http.ServeFileFS.
func serveFileIfExists(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) bool {
	f, err := fsys.Open(name)
	if err != nil {
		return false
	}
	st, statErr := f.Stat()
	_ = f.Close()
	if statErr != nil || st.IsDir() {
		return false
	}
	setAssetCacheHeaders(w, name)
	if acceptsGzip(r) {
		if gz, ok := webuiGzipAssets()[name]; ok {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Add("Vary", "Accept-Encoding")
			w.Header().Set("Content-Type", contentTypeFor(name))
			w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
			if r.Method != http.MethodHead {
				_, _ = w.Write(gz)
			}
			return true
		}
	}
	http.ServeFileFS(w, r, fsys, name)
	return true
}

// contentTypeFor maps a source asset name to its Content-Type (the gzip payload
// is served with the ORIGINAL file's type).
func contentTypeFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json"
	case ".txt", ".map":
		return "text/plain; charset=utf-8"
	case ".xml":
		return "application/xml"
	case ".ico":
		return "image/x-icon"
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}