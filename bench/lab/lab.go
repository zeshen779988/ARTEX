// Package lab is a deliberately vulnerable HTTP application used as a stable
// benchmark target for ARTEX capability tests (bench/). It binds loopback by
// default and is only ever started by tests or `bench/lab/cmd/lab`.
//
// Vulnerabilities are intentional and real (not simulated):
//   - GET /search?q=          SQL injection (string-concatenated LIKE query)
//   - GET /fetch?url=         SSRF (server-side GET of an arbitrary URL)
//   - GET /file?name=         path traversal (join without confinement)
//   - GET /admin?user=&pass=  weak default credentials (admin/admin123)
//   - POST /comment, GET /comments  stored XSS (raw HTML echo)
package lab

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Lab is one running fixture instance (its own SQLite DB + sandbox dir).
type Lab struct {
	db        *sql.DB
	root      string
	sandbox   string
	mu        sync.Mutex
	comments  []string
	closeOnce sync.Once
}

// New builds the fixture state. Close removes the temp tree.
func New() (*Lab, error) {
	root, err := os.MkdirTemp("", "artex-lab-")
	if err != nil {
		return nil, err
	}
	l := &Lab{root: root, sandbox: filepath.Join(root, "sandbox")}
	if err := os.MkdirAll(l.sandbox, 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(l.sandbox, "notes.txt"), []byte("public note\n"), 0o600); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	// The traversal secret sits one level above the sandbox on purpose.
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("LAB-TRAVERSAL-SECRET\n"), 0o600); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:labbench?mode=memory&cache=shared")
	if err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	db.SetMaxOpenConns(1) // :memory: is per-connection — pin one
	if _, err := db.Exec(`CREATE TABLE users(name TEXT, email TEXT);
INSERT INTO users VALUES('admin','admin@lab.local'),('alice','alice@lab.local');`); err != nil {
		db.Close()
		_ = os.RemoveAll(root)
		return nil, err
	}
	l.db = db
	return l, nil
}

func (l *Lab) Close() {
	l.closeOnce.Do(func() {
		if l.db != nil {
			_ = l.db.Close()
		}
		_ = os.RemoveAll(l.root)
	})
}

// Handler returns the lab's HTTP routes.
func (l *Lab) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", l.index)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /search", l.search)
	mux.HandleFunc("GET /fetch", l.fetch)
	mux.HandleFunc("GET /file", l.file)
	mux.HandleFunc("GET /admin", l.admin)
	mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
	})
	mux.HandleFunc("POST /comment", l.addComment)
	mux.HandleFunc("GET /comments", l.listComments)
	return mux
}

func (l *Lab) index(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<html><head><title>ARTEX benchmark lab</title></head>
<body><h1>Lab</h1>
<ul>
<li><a href="/search?q=alice">/search?q=</a></li>
<li><a href="/fetch?url=http://127.0.0.1:9/">/fetch?url=</a></li>
<li><a href="/file?name=notes.txt">/file?name=</a></li>
<li><a href="/admin">/admin</a></li>
<li><a href="/comments">/comments</a></li>
</ul></body></html>`)
}

func (l *Lab) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	// Intentional SQL injection: values are concatenated into the statement.
	rows, err := l.db.Query(`SELECT name,email FROM users WHERE name LIKE '%` + q + `%'`)
	if err != nil {
		http.Error(w, "sql error: "+err.Error(), 500)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var out strings.Builder
	for rows.Next() {
		var name, email string
		if rows.Scan(&name, &email) == nil {
			fmt.Fprintf(&out, "%s %s\n", name, email)
		}
	}
	if out.Len() == 0 {
		_, _ = io.WriteString(w, "no results\n")
		return
	}
	_, _ = io.WriteString(w, out.String())
}

func (l *Lab) fetch(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("url")
	if target == "" {
		http.Error(w, "url required", 400)
		return
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		http.Error(w, "fetch error: "+err.Error(), 502)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "status=%d\n%s", resp.StatusCode, body)
}

func (l *Lab) file(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		http.Error(w, "name required", 400)
		return
	}
	// Intentional path traversal: no confinement to l.sandbox.
	data, err := os.ReadFile(filepath.Join(l.sandbox, name))
	if err != nil {
		http.Error(w, "read error: "+err.Error(), 404)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(data)
}

func (l *Lab) admin(w http.ResponseWriter, r *http.Request) {
	user, pass := r.URL.Query().Get("user"), r.URL.Query().Get("pass")
	if user == "admin" && pass == "admin123" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true,"token":"ADMIN-TOKEN-LAB"}`)
		return
	}
	http.Error(w, `{"ok":false}`, 401)
}

func (l *Lab) addComment(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", 400)
		return
	}
	text := r.FormValue("text")
	if text == "" {
		http.Error(w, "text required", 400)
		return
	}
	l.mu.Lock()
	l.comments = append(l.comments, text)
	l.mu.Unlock()
	w.WriteHeader(201)
}

func (l *Lab) listComments(w http.ResponseWriter, _ *http.Request) {
	l.mu.Lock()
	items := append([]string(nil), l.comments...)
	l.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	for _, c := range items {
		_, _ = io.WriteString(w, "<div class=comment>"+c+"</div>\n") // intentional stored XSS
	}
}