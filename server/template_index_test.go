package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeNucleiTemplate(t *testing.T, dir, file, body string) string {
	t.Helper()
	p := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const log4jTemplate = `id: CVE-2021-44228

info:
  name: Apache Log4j2 - Remote Code Execution
  author: pdteam
  severity: critical
  description: Apache Log4j2 JNDI RCE
  tags: cve,cve2021,rce,log4j,oast

requests:
  - method: GET
    path:
      - "{{BaseURL}}"
`

const nginxTemplate = `id: tech-detect-nginx

info:
  name: Nginx Detection
  severity: info
  tags: tech,nginx

http:
  - method: GET
    matchers:
      - type: word
        words:
          - "nginx"
`

func TestSearchTemplatesMatchesCVEAndTags(t *testing.T) {
	dir := t.TempDir()
	log4jPath := writeNucleiTemplate(t, dir, "cves/2021/CVE-2021-44228.yaml", log4jTemplate)
	writeNucleiTemplate(t, dir, "technologies/nginx.yaml", nginxTemplate)
	t.Setenv("ARTEX_TEMPLATE_DIRS", dir)

	hits, total, indexed, dirs := searchTemplates("CVE-2021-44228", "", 10)
	if len(dirs) != 1 || indexed != 2 {
		t.Fatalf("indexed=%d dirs=%v, want 2 templates in 1 dir", indexed, dirs)
	}
	if total != 1 || len(hits) != 1 {
		t.Fatalf("total=%d hits=%d, want the log4j template only", total, len(hits))
	}
	if hits[0].ID != "CVE-2021-44228" || hits[0].Severity != "critical" {
		t.Fatalf("unexpected hit: %+v", hits[0])
	}
	if hits[0].Path != log4jPath {
		t.Fatalf("path=%s, want %s", hits[0].Path, log4jPath)
	}
	if !strings.Contains(hits[0].CVEs, "CVE-2021-44228") {
		t.Fatalf("cves=%q", hits[0].CVEs)
	}
	if !strings.Contains(hits[0].Name, "Log4j2") {
		t.Fatalf("name=%q", hits[0].Name)
	}

	// Product keyword hits the tech-detect template via name/tags.
	hits, total, _, _ = searchTemplates("nginx", "", 10)
	if total != 1 || hits[0].ID != "tech-detect-nginx" || hits[0].Severity != "info" {
		t.Fatalf("nginx search: total=%d hits=%+v", total, hits)
	}

	// Severity filter narrows results.
	if _, total, _, _ = searchTemplates("nginx", "critical", 10); total != 0 {
		t.Fatalf("severity filter failed: total=%d", total)
	}
}

func TestSearchTemplatesEmptyDirs(t *testing.T) {
	t.Setenv("ARTEX_TEMPLATE_DIRS", "")
	hits, total, indexed, dirs := searchTemplates("log4j", "", 10)
	if hits != nil || total != 0 || indexed != 0 || dirs != nil {
		t.Fatalf("empty config should return nothing, got hits=%v total=%d indexed=%d dirs=%v", hits, total, indexed, dirs)
	}
}

func TestParseNucleiTemplateRejectsNonTemplate(t *testing.T) {
	if _, ok := parseNucleiTemplate("x.yaml", []byte("info:\n  name: no id here\n")); ok {
		t.Fatal("body without an id must not parse as a template")
	}
}