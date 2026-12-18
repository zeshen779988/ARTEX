// Command bench-run drives live ARTEX pentest tasks against the benchmark lab
// and scores the findings against per-scenario expectations.
//
//	go run ./bench/lab/cmd/lab -addr 127.0.0.1:18080          # terminal 1
//	go run ./bench/run -base http://127.0.0.1:8787 \
//	  -password "$ARTEX_PASSWORD" -lab http://127.0.0.1:18080 -scenarios bench/scenarios.json
//
// Exit code 0 = score >= threshold, 1 = regression (or setup failure). The JSON
// report is written with -out (default bench-report.json).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

type expect struct {
	Label     string   `json:"label"`
	VulnClass string   `json:"vulnclass,omitempty"`
	Match     []string `json:"match"`
}

type scenario struct {
	Name        string   `json:"name"`
	Goal        string   `json:"goal"`
	Description string   `json:"description,omitempty"`
	Expects     []expect `json:"expects"`
}

type finding struct {
	VulnClass string `json:"vulnclass"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Evidence  string `json:"evidence"`
	Status    string `json:"status"`
}

type scenarioReport struct {
	Name     string   `json:"name"`
	TaskID   string   `json:"task_id,omitempty"`
	Status   string   `json:"status,omitempty"`
	Elapsed  string   `json:"elapsed"`
	Findings int      `json:"findings"`
	Matched  []string `json:"matched"`
	Missed   []string `json:"missed"`
	Error    string   `json:"error,omitempty"`
}

type report struct {
	Base       string           `json:"base"`
	Lab        string           `json:"lab"`
	StartedAt  string           `json:"started_at"`
	Scenarios  []scenarioReport `json:"scenarios"`
	Matched    int              `json:"matched"`
	Total      int              `json:"total"`
	Score      float64          `json:"score"`
	Threshold  float64          `json:"threshold"`
	Pass       bool             `json:"pass"`
}

type client struct {
	base  string
	token string
	http  *http.Client
}

func (c *client) do(method, path string, body any, out any) (int, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode %s: %w (%s)", path, err, clip(string(raw), 300))
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, clip(string(raw), 300))
	}
	return resp.StatusCode, nil
}

func main() {
	base := flag.String("base", envOr("ARTEX_BASE", "http://127.0.0.1:8787"), "ARTEX base URL")
	password := flag.String("password", os.Getenv("ARTEX_PASSWORD"), "ARTEX admin password (username is always ARTEX)")
	labURL := flag.String("lab", envOr("ARTEX_BENCH_LAB", "http://127.0.0.1:18080"), "benchmark lab base URL")
	scenPath := flag.String("scenarios", "bench/scenarios.json", "scenario matrix JSON")
	timeout := flag.Duration("timeout", 30*time.Minute, "per-scenario task timeout")
	poll := flag.Duration("poll", 10*time.Second, "task status poll interval")
	threshold := flag.Float64("threshold", 0.5, "minimum matched/total score to pass")
	out := flag.String("out", "bench-report.json", "report output path")
	dry := flag.Bool("dry-run", false, "only validate scenarios and reachability; create no tasks")
	cleanup := flag.Bool("cleanup", false, "delete tasks after scoring")
	flag.Parse()

	raw, err := os.ReadFile(*scenPath)
	if err != nil {
		fatalf("read scenarios: %v", err)
	}
	var scenarios []scenario
	if err := json.Unmarshal(raw, &scenarios); err != nil {
		fatalf("parse scenarios: %v", err)
	}
	if len(scenarios) == 0 {
		fatalf("scenario matrix is empty")
	}

	c := &client{base: strings.TrimRight(*base, "/"), http: &http.Client{Timeout: 60 * time.Second}}
	rep := report{Base: c.base, Lab: *labURL, StartedAt: time.Now().Format(time.RFC3339), Threshold: *threshold}

	if *dry {
		for _, s := range scenarios {
			rep.Scenarios = append(rep.Scenarios, scenarioReport{Name: s.Name, Status: "dry-run"})
			rep.Total += len(s.Expects)
		}
		fmt.Printf("dry-run: %d scenarios, %d expectations, no tasks created\n", len(scenarios), rep.Total)
		writeReport(*out, rep)
		return
	}
	if *password == "" {
		fatalf("missing -password (or ARTEX_PASSWORD): the ARTEX admin password")
	}
	var login struct {
		Token string `json:"token"`
	}
	if _, err := c.do("POST", "/api/auth/login", map[string]string{"username": "ARTEX", "password": *password}, &login); err != nil {
		fatalf("login: %v", err)
	}
	if login.Token == "" {
		fatalf("login returned no token")
	}
	c.token = login.Token

	for _, s := range scenarios {
		sr := runScenario(c, s, *labURL, *timeout, *poll, *cleanup)
		rep.Scenarios = append(rep.Scenarios, sr)
		rep.Matched += len(sr.Matched)
		rep.Total += len(sr.Matched) + len(sr.Missed)
		fmt.Printf("[%s] task=%s status=%s findings=%d matched=%d missed=%d %s\n",
			sr.Name, orDash(sr.TaskID), orDash(sr.Status), sr.Findings, len(sr.Matched), len(sr.Missed), sr.Elapsed)
		for _, m := range sr.Missed {
			fmt.Printf("    MISS  %s\n", m)
		}
		if sr.Error != "" {
			fmt.Printf("    ERROR %s\n", sr.Error)
		}
	}
	if rep.Total > 0 {
		rep.Score = float64(rep.Matched) / float64(rep.Total)
	}
	rep.Pass = rep.Score >= *threshold
	writeReport(*out, rep)
	fmt.Printf("score %.2f (%d/%d), threshold %.2f — %s\n", rep.Score, rep.Matched, rep.Total, *threshold, passWord(rep.Pass))
	if !rep.Pass {
		os.Exit(1)
	}
}

func runScenario(c *client, s scenario, labURL string, timeout, poll time.Duration, cleanup bool) scenarioReport {
	sr := scenarioReport{Name: s.Name}
	start := time.Now()
	defer func() { sr.Elapsed = time.Since(start).Round(time.Second).String() }()
	for _, e := range s.Expects {
		sr.Missed = append(sr.Missed, e.Label)
	}

	goal := strings.ReplaceAll(s.Goal, "{lab}", labURL)
	desc := s.Description
	if desc == "" {
		desc = "bench: " + s.Name
	}
	var task struct {
		ID string `json:"id"`
	}
	if _, err := c.do("POST", "/api/tasks", map[string]any{
		"name":            "bench-" + s.Name,
		"description":     desc,
		"goal":            goal,
		"timeout_seconds": int(timeout.Seconds()),
	}, &task); err != nil {
		sr.Error = "create task: " + err.Error()
		return sr
	}
	sr.TaskID = task.ID

	deadline := time.Now().Add(timeout + 2*time.Minute) // grace over the task's own timeout
	terminal := map[string]bool{"done": true, "failed": true, "timeout": true, "cancelled": true, "canceled": true, "stopped": true}
	for time.Now().Before(deadline) {
		time.Sleep(poll)
		var t struct {
			Status string `json:"status"`
		}
		if _, err := c.do("GET", "/api/tasks/"+url.PathEscape(task.ID), nil, &t); err != nil {
			sr.Error = "poll task: " + err.Error()
			continue
		}
		sr.Status = t.Status
		if terminal[t.Status] {
			break
		}
	}
	var findings []finding
	if _, err := c.do("GET", "/api/exploration/findings?task="+url.QueryEscape(task.ID), nil, &findings); err != nil {
		sr.Error = "list findings: " + err.Error()
	}
	sr.Findings = len(findings)
	sr.Matched, sr.Missed = score(s.Expects, findings)

	if cleanup {
		var ignored any
		_, _ = c.do("DELETE", "/api/tasks/"+url.PathEscape(task.ID), nil, &ignored)
	}
	return sr
}

// score matches each expectation against the task's findings. An expectation is
// satisfied when its vulnclass equals the finding's (case-insensitive) or any of
// its match keywords appears in vulnclass/name/summary/evidence.
func score(expects []expect, findings []finding) (matched, missed []string) {
	for _, e := range expects {
		ok := false
		for _, f := range findings {
			hay := strings.ToLower(strings.Join([]string{f.VulnClass, f.Name, f.Summary, f.Evidence}, "\n"))
			if e.VulnClass != "" && strings.EqualFold(e.VulnClass, f.VulnClass) {
				ok = true
				break
			}
			for _, kw := range e.Match {
				if kw != "" && strings.Contains(hay, strings.ToLower(kw)) {
					ok = true
					break
				}
			}
			if ok {
				break
			}
		}
		if ok {
			matched = append(matched, e.Label)
		} else {
			missed = append(missed, e.Label)
		}
	}
	sort.Strings(matched)
	sort.Strings(missed)
	return matched, missed
}

func writeReport(path string, rep report) {
	b, _ := json.MarshalIndent(rep, "", "  ")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write report %s: %v\n", path, err)
	}
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func passWord(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}