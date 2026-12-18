package server

import (
	"testing"

	"github.com/Autumn-27/artex/traffic"
)

func TestClassifyAttack(t *testing.T) {
	cases := []struct {
		url  string
		body string
		dir  string
		tech string
	}{
		{"http://10.0.0.1/login?username=admin&password=123456", "", attackDirAuth, "口令爆破"},
		{"http://10.0.0.1/item?id=1%20union%20select%201,2,3", "", attackDirInjection, "SQL 注入"},
		{"http://10.0.0.1/x?c=;id", "", attackDirInjection, "命令注入"},
		{"http://10.0.0.1/../../etc/passwd", "", attackDirFile, "路径穿越"},
		{"http://10.0.0.1/search?q=<script>alert(1)</script>", "", attackDirWeb, "XSS"},
		{"http://10.0.0.1/fetch?url=http://169.254.169.254/latest", "", attackDirWeb, "SSRF"},
		{"http://10.0.0.1/.git/config", "", attackDirWeb, "目录/文件探测"},
		{"http://10.0.0.1/robots.txt", "", attackDirWeb, "敏感信息探测"},
		{"http://10.0.0.1/api", "{\"payload\":\"rO0ABXNy\"}", attackDirDeser, "反序列化"},
		{"http://10.0.0.1/hello", "", attackDirOther, "未分类访问"},
	}
	for _, c := range cases {
		dir, tech, _ := classifyAttack(c.url, []byte(c.body))
		if dir != c.dir || tech != c.tech {
			t.Errorf("classifyAttack(%q, %q) = (%s, %s), want (%s, %s)", c.url, c.body, dir, tech, c.dir, c.tech)
		}
	}
}

func TestEREngineAggregatesByTargetAndSource(t *testing.T) {
	e := NewEREngine()
	e.OnTraffic(traffic.RecordEvent{Host: "10.0.0.1", Method: "GET", URL: "http://10.0.0.1/login?username=admin&password=x", Status: 200, SourceIP: "203.0.113.9"})
	e.OnTraffic(traffic.RecordEvent{Host: "10.0.0.1", Method: "GET", URL: "http://10.0.0.1/item?id=1 union select 1", Status: 500, SourceIP: "203.0.113.9"})
	e.OnTraffic(traffic.RecordEvent{Host: "10.0.0.1:8080", Method: "GET", URL: "http://10.0.0.1:8080/.git/config", Status: 404, SourceIP: "198.51.100.7"})

	snap, err := e.Snapshot(nil)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Summary.Events != 3 {
		t.Fatalf("events = %d, want 3", snap.Summary.Events)
	}
	if snap.Summary.Sources != 2 || snap.Summary.Targets != 2 {
		t.Fatalf("sources=%d targets=%d, want 2/2", snap.Summary.Sources, snap.Summary.Targets)
	}
	// 目标 10.0.0.1 有 2 条事件（认证 + 注入），两个源 IP 中只有 203.0.113.9 打它
	var tgt *AttackTarget
	for i := range snap.Targets {
		if snap.Targets[i].Target == "10.0.0.1" {
			tgt = &snap.Targets[i]
		}
	}
	if tgt == nil {
		t.Fatalf("target 10.0.0.1 missing: %+v", snap.Targets)
	}
	if tgt.EventCount != 2 || tgt.SourceCount != 1 || tgt.MaxSeverity != "critical" {
		t.Fatalf("target agg = %+v", *tgt)
	}
	if tgt.Directions[attackDirAuth] != 1 || tgt.Directions[attackDirInjection] != 1 {
		t.Fatalf("target directions = %+v", tgt.Directions)
	}
	// 源画像
	var src *AttackSource
	for i := range snap.Sources {
		if snap.Sources[i].IP == "203.0.113.9" {
			src = &snap.Sources[i]
		}
	}
	if src == nil || src.EventCount != 2 || len(src.Targets) != 1 || src.Targets[0] != "10.0.0.1" {
		t.Fatalf("source agg = %+v", src)
	}
	// 时间线 & 方向分布非空
	if len(snap.AttackDirs) == 0 {
		t.Fatal("attack_dirs empty")
	}
	if len(snap.Recent) != 3 {
		t.Fatalf("recent = %d, want 3", len(snap.Recent))
	}
}

func TestEREngineSubscribeReceives(t *testing.T) {
	e := NewEREngine()
	ch, cancel := e.Subscribe()
	defer cancel()
	e.OnTraffic(traffic.RecordEvent{Host: "10.0.0.2", Method: "POST", URL: "http://10.0.0.2/x?c=;id", Status: 200, SourceIP: "1.2.3.4"})
	select {
	case ev := <-ch:
		if ev.Direction != attackDirInjection || ev.SourceIP != "1.2.3.4" || ev.Target != "10.0.0.2" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatal("subscriber got no event")
	}
}

func TestERNoteAndBlockFlag(t *testing.T) {
	e := NewEREngine()
	e.AddNote("block:1.2.3.4", "封禁")
	e.OnTraffic(traffic.RecordEvent{Host: "10.0.0.3", Method: "GET", URL: "http://10.0.0.3/robots.txt", Status: 200, SourceIP: "1.2.3.4"})
	snap, _ := e.Snapshot(nil)
	if len(snap.Sources) != 1 || !snap.Sources[0].Blocked {
		t.Fatalf("block flag not reflected: %+v", snap.Sources)
	}
}
