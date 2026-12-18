"""ARTEX UI 预览服务器：静态文件(out/) + /api 反代到线上后端 + /__seed 注入主题 cookie。

用法：python -I preview_server.py [port] [root]
  port 默认 8799，root 默认 ../../web/out（相对本文件）。
截图：/__seed?mode=dark&preset=default&font=geist&to=/dashboard/
"""

import http.client
import os
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, unquote, urlsplit

PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 8799
ROOT = os.path.realpath(
    sys.argv[2] if len(sys.argv) > 2 else os.path.join(os.path.dirname(__file__), "..", "..", "web", "out")
)
BACKEND = ("127.0.0.1", 8787)

MIME = {
    ".html": "text/html; charset=utf-8",
    ".js": "text/javascript; charset=utf-8",
    ".mjs": "text/javascript; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".json": "application/json; charset=utf-8",
    ".svg": "image/svg+xml",
    ".png": "image/png",
    ".jpg": "image/jpeg",
    ".jpeg": "image/jpeg",
    ".gif": "image/gif",
    ".ico": "image/x-icon",
    ".webp": "image/webp",
    ".woff": "font/woff",
    ".woff2": "font/woff2",
    ".ttf": "font/ttf",
    ".otf": "font/otf",
    ".txt": "text/plain; charset=utf-8",
    ".map": "application/json",
    ".wasm": "application/wasm",
}

HOP = {"connection", "keep-alive", "transfer-encoding", "upgrade", "proxy-authenticate", "proxy-authorization", "te", "trailers", "host"}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):  # 静默默认日志
        pass

    # ---- API 反代 ----
    def proxy(self):
        try:
            conn = http.client.HTTPConnection(*BACKEND, timeout=30)
            body = None
            length = self.headers.get("Content-Length")
            if length:
                body = self.rfile.read(int(length))
            headers = {k: v for k, v in self.headers.items() if k.lower() not in HOP and k.lower() != "accept-encoding"}
            conn.request(self.command, self.path, body=body, headers=headers)
            resp = conn.getresponse()
            ctype = resp.getheader("Content-Type", "")
            name = self.command
            # SSE 流：无 Content-Length，靠 Connection: close 界定，边读边转发。
            if "text/event-stream" in ctype:
                self.send_response(resp.status)
                for k, v in resp.getheaders():
                    if k.lower() not in HOP:
                        self.send_header(k, v)
                self.send_header("Cache-Control", "no-store")
                self.send_header("Connection", "close")
                self.end_headers()
                self.close_connection = True
                try:
                    while True:
                        chunk = resp.read(8192)
                        if not chunk:
                            break
                        self.wfile.write(chunk)
                        self.wfile.flush()
                except Exception:
                    pass
                conn.close()
                return
            # 普通响应：整体读取后回填 Content-Length（上游 chunked 已被 http.client 解码）。
            data = resp.read()
            self.send_response(resp.status)
            for k, v in resp.getheaders():
                if k.lower() not in HOP and k.lower() != "content-length":
                    self.send_header(k, v)
            self.send_header("Content-Length", str(len(data)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            if name != "HEAD":
                self.wfile.write(data)
            conn.close()
        except (BrokenPipeError, ConnectionResetError):
            pass
        except Exception as e:  # 后端不可达等 → 502
            try:
                self.send_response(502)
                self.send_header("Content-Type", "text/plain; charset=utf-8")
                self.end_headers()
                self.wfile.write(f"proxy error: {e}".encode())
            except Exception:
                pass

    # ---- 主题 cookie 注入 ----
    def seed(self):
        q = parse_qs(urlsplit(self.path).query)
        target = q.get("to", ["/"])[0]
        cookies = []
        for key, val in (
            ("theme_mode", q.get("mode", [""])[0]),
            ("theme_preset", q.get("preset", [""])[0]),
            ("font", q.get("font", [""])[0]),
            ("sidebar_variant", q.get("variant", [""])[0]),
            ("sidebar_collapsible", q.get("collapsible", [""])[0]),
        ):
            if val:
                cookies.append(f"{key}={val}; Path=/")
        self.send_response(302)
        for c in cookies:
            self.send_header("Set-Cookie", c)
        self.send_header("Location", target)
        self.send_header("Content-Length", "0")
        self.end_headers()

    # ---- 静态文件 ----
    def resolve(self):
        path = unquote(urlsplit(self.path).path)
        fs = os.path.realpath(os.path.join(ROOT, path.lstrip("/")))
        if fs != ROOT and not fs.startswith(ROOT + os.sep):
            return None, False
        if os.path.isfile(fs):
            return fs, False
        if os.path.isdir(fs):
            idx = os.path.join(fs, "index.html")
            if os.path.isfile(idx):
                return idx, not path.endswith("/")
            return None, False
        html = fs + ".html"
        if os.path.isfile(html):
            return html, False
        idx2 = os.path.join(fs, "index.html")
        if os.path.isfile(idx2):
            return idx2, not path.endswith("/")
        return None, False

    def send_static(self, fs):
        ext = os.path.splitext(fs)[1].lower()
        with open(fs, "rb") as f:
            data = f.read()
        self.send_response(200)
        self.send_header("Content-Type", MIME.get(ext, "application/octet-stream"))
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)

    def do_HEAD(self):
        self.do_GET()

    def do_GET(self):
        if self.path.startswith("/api/"):
            return self.proxy()
        if self.path.startswith("/__seed"):
            return self.seed()
        fs, redirect = self.resolve()
        if fs and redirect:
            loc = unquote(urlsplit(self.path).path) + "/"
            self.send_response(301)
            self.send_header("Location", loc)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if fs:
            return self.send_static(fs)
        nf = os.path.join(ROOT, "404.html")
        if os.path.isfile(nf):
            self.send_static(nf)
        else:
            self.send_error(404)

    def do_POST(self):
        if self.path.startswith("/api/"):
            return self.proxy()
        self.send_error(404)

    do_PUT = do_POST
    do_DELETE = do_POST
    do_PATCH = do_POST
    do_OPTIONS = do_POST


if __name__ == "__main__":
    print(f"serving {ROOT} on http://127.0.0.1:{PORT}  (api -> {BACKEND[0]}:{BACKEND[1]})", flush=True)
    ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
