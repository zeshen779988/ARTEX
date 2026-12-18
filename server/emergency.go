package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/traffic"
)

// 应急响应（Emergency Response）引擎：把"谁（源 IP）正在对"哪个目标（目标 IP/域名）"
// "做什么（攻击方向与攻击定位）"聚合为按资产的攻击态势，供 /function/emergency 大屏展示。
//
// 数据来源（全部只读复用现有子系统，不新增采集面）：
//   - traffic 录制代理的 RecordEvent → 实时事件流（毫秒级，供 SSE 推送与"当前突发"）；
//   - traffic 的 SQLite 索引 → 历史事件（分页/时间线回放）；
//   - assets（IP/域名/服务）→ 被攻击资产与"未受控端口"态势；
//   - findings → 已定位的漏洞（作为"攻击定位"依据）；
//   - tasks（含运行中/暂停任务）→ 受影响任务与处置依据（暂停/恢复）。

// ---------- 事件与分类 ----------

// 攻击方向分类（direction）与攻击定位（technique）。
const (
	attackDirRecon    = "recon"    // 侦察探测
	attackDirAuth     = "auth"     // 认证爆破
	attackDirInjection = "injection" // 注入
	attackDirFile     = "file"     // 文件/上传/路径穿越
	attackDirWeb      = "web"      // 常见 Web 漏洞
	attackDirDeser    = "deser"    // 反序列化/命令执行
	attackDirOther    = "other"    // 其他
)

var attackDirectionLabels = map[string]string{
	attackDirRecon:    "侦察探测",
	attackDirAuth:     "认证爆破",
	attackDirInjection: "注入攻击",
	attackDirFile:     "文件与路径",
	attackDirWeb:      "Web 漏洞",
	attackDirDeser:    "反序列化/RCE",
	attackDirOther:    "其他探测",
}

// 识别规则（按 URL/请求体关键字），顺序敏感：先强特征后弱特征。
var attackRules = []struct {
	dir  string
	tech string
	re   []string
}{
	{attackDirInjection, "SQL 注入", []string{"union select", "' or '1'='1", "or 1=1", "sleep(", "benchmark(", "extractvalue(", "updatexml(", "select * from", "information_schema"}},
	{attackDirInjection, "命令注入", []string{";id", "|id", "&&id", "wget http", "curl http://", "$(", "`id`", ";/bin/sh", "cmd.exe", "powershell -e"}},
	{attackDirDeser, "反序列化", []string{"ro0ab", "aced0005", "__reduce__", "jndi:ldap", "jndi:rmi", "readobject"}},
	{attackDirFile, "路径穿越", []string{"../", "..\\", "%2e%2e", "/etc/passwd", "c:\\windows\\win.ini"}},
	{attackDirFile, "文件上传", []string{"multipart/form-data", "webshell", ".jsp", ".php", "eval(", "assert(", "base64_decode"}},
	{attackDirDeser, "表达式注入", []string{"${jndi", "{{", "${7*7}", "%{7*7}", "java.lang.Runtime", "ognl"}},
	{attackDirAuth, "口令爆破", []string{"password=", "passwd=", "pwd=", "username=", "user=", "admin:", "root:", "login", "signin"}},
	{attackDirWeb, "XSS", []string{"<script", "javascript:", "onerror=", "onload=", "alert(1)", "document.cookie"}},
	{attackDirWeb, "SSRF", []string{"http://127.0.0.1", "http://169.254.169.254", "file://", "gopher://", "dict://"}},
	{attackDirWeb, "目录/文件探测", []string{".git/", ".env", ".svn", "backup", "wp-admin", "phpmyadmin", "actuator", "swagger", "admin", "manage"}},
	{attackDirWeb, "敏感信息探测", []string{"robots.txt", "sitemap.xml", "crossdomain.xml", "phpinfo", "server-status", "trace"}},
	{attackDirRecon, "扫描探测", []string{"nmap", "masscan", "fuzz", "dirsearch", "gobuster", "nikto", "sqlmap"}},
}

// classifyAttack 按 URL 与请求体内容判定攻击方向与定位。
func classifyAttack(rawURL string, body []byte) (dir, tech, evidence string) {
	hay := strings.ToLower(rawURL)
	if dec, err := url.QueryUnescape(rawURL); err == nil {
		hay += "\n" + strings.ToLower(dec)
	}
	if len(body) > 0 {
		bs := string(body)
		hay += "\n" + strings.ToLower(bs)
		if dec, err := url.QueryUnescape(bs); err == nil {
			hay += "\n" + strings.ToLower(dec)
		}
	}
	for _, r := range attackRules {
		for _, kw := range r.re {
			if strings.Contains(hay, kw) {
				if dir == "" {
					dir, tech = r.dir, r.tech
				}
				if evidence == "" {
					evidence = kw
				}
				break
			}
		}
		if dir != "" && evidence != "" {
			break
		}
	}
	if dir == "" {
		dir, tech = attackDirOther, "未分类访问"
	}
	return dir, tech, evidence
}

// attackDirLabel 返回方向中文名。
func attackDirLabel(d string) string {
	if v, ok := attackDirectionLabels[d]; ok {
		return v
	}
	return d
}

// ---------- 事件模型 ----------

// AttackEvent 是应急响应大屏的事件单元（一次被识别的攻击行为）。
type AttackEvent struct {
	ID        string `json:"id"`
	TS        int64  `json:"ts"`
	SourceIP  string `json:"source_ip"`
	Target    string `json:"target"`     // host[:port] 或 IP
	TargetIP  string `json:"target_ip"`  // 目标 IP（若可判定）
	Method    string `json:"method"`
	Path      string `json:"path"`
	Status    int    `json:"status"`
	Direction string `json:"direction"`   // recon|auth|injection|file|web|deser|other
	DirLabel  string `json:"dir_label"`
	Tech      string `json:"tech"`        // 攻击定位（SQL 注入/口令爆破…）
	Evidence  string `json:"evidence,omitempty"`
	Severity  string `json:"severity"`    // critical|high|medium|low
	TaskID    string `json:"task_id,omitempty"`
	FindingID string `json:"finding_id,omitempty"`
	Note      string `json:"note,omitempty"`
}

// AttackTarget 是按目标聚合的攻击态势卡片。
type AttackTarget struct {
	Target      string        `json:"target"`
	TargetIP    string        `json:"target_ip"`
	Host        string        `json:"host"`
	Port        int           `json:"port"`
	TaskID      string        `json:"task_id,omitempty"`
	FirstTS     int64         `json:"first_ts"`
	LastTS      int64         `json:"last_ts"`
	EventCount  int           `json:"event_count"`
	SourceCount int           `json:"source_count"`
	MaxSeverity string        `json:"max_severity"`
	Directions  map[string]int `json:"directions"`
	Sources     []AttackSource `json:"sources"`
	Findings    int           `json:"findings"`
	Escalated   bool          `json:"escalated"`
	Status      string        `json:"status"` // active|cooling|normal|untracked
	Untracked   bool          `json:"untracked"`
}

// AttackSource 是按源 IP 聚合的攻击者画像。
type AttackSource struct {
	IP         string         `json:"ip"`
	EventCount int            `json:"event_count"`
	FirstTS    int64          `json:"first_ts"`
	LastTS     int64          `json:"last_ts"`
	MaxSeverity string        `json:"max_severity"`
	Directions map[string]int `json:"directions"`
	Techniques map[string]int `json:"techniques"`
	Targets    []string       `json:"targets"`
	Status     string         `json:"status"` // active|watch|bg
	Note       string         `json:"note,omitempty"`
	Blocked    bool           `json:"blocked"`
}

// ---------- 采集引擎 ----------

// erEvent 是内存环形缓冲里的事件（含来源分类）。
type erEvent struct {
	AttackEvent
	raw *traffic.RecordEvent
}

// EREngine 管理应急响应的事件缓冲与实时订阅。
type EREngine struct {
	mu       sync.RWMutex
	events   []*erEvent // 环形缓冲（最新在后）
	maxFirst int
	subs     map[chan AttackEvent]struct{}
	seenHost map[string]int
	notes    map[string]string // 人工备注（source/key）
	stats    erCounters
	lastTick time.Time
	seq      int64
}

type erCounters struct {
	Received  int64
	Classified int64
}

const erRingSize = 2000
const erSubBuffer = 128

// NewEREngine 构造应急响应引擎。
func NewEREngine() *EREngine {
	return &EREngine{
		events:   make([]*erEvent, 0, erRingSize),
		subs:     map[chan AttackEvent]struct{}{},
		seenHost: map[string]int{},
		notes:    map[string]string{},
		lastTick: time.Now(),
	}
}

// OnTraffic 接收流量录制事件（由 Manager 的 RecordHook 转发；非阻塞）。
func (e *EREngine) OnTraffic(ev traffic.RecordEvent) {
	if e == nil {
		return
	}
	evN := classifyEvent(ev)
	e.mu.Lock()
	e.seq++
	evN.ID = "er-" + strconv.FormatInt(time.Now().Unix(), 10) + "-" + strconv.FormatInt(e.seq, 10)
	e.stats.Received++
	e.stats.Classified++
	e.seenHost[ev.Host]++
	e.events = append(e.events, &erEvent{AttackEvent: evN, raw: &ev})
	if len(e.events) > erRingSize {
		e.events = e.events[len(e.events)-erRingSize:]
	}
	subs := make([]chan AttackEvent, 0, len(e.subs))
	for ch := range e.subs {
		subs = append(subs, ch)
	}
	e.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- evN:
		default:
			// 慢消费者：丢弃本次推送，由客户端重拉快照兜底。
		}
	}
}

// classifyEvent 把一条流量记录转成攻击事件。
func classifyEvent(ev traffic.RecordEvent) AttackEvent {
	dir, tech, evidence := classifyAttack(ev.URL, ev.RequestBody)
	u, _ := url.Parse(ev.URL)
	path := ""
	host := ev.Host
	if u != nil {
		path = u.EscapedPath()
		if path == "" {
			path = "/"
		}
		if u.Host != "" {
			host = u.Host
		}
	}
	hostOnly := host
	port := 0
	if h, p, err := splitHostPort(host); err == nil {
		hostOnly, port = h, p
	}
	target := host
	if port > 0 {
		target = hostOnly + ":" + strconv.Itoa(port)
	}
	src := strings.TrimSpace(ev.SourceIP)
	if src == "" {
		src = peerIP(ev.URL, ev.Host)
	}
	return AttackEvent{
		ID:        "er-" + time.Now().Format("20060102150405") + "-" + strconv.FormatInt(time.Now().UnixNano()%1e9, 10),
		TS:        time.Now().Unix(),
		SourceIP:  src,
		Target:    target,
		Method:    ev.Method,
		Path:      path,
		Status:    ev.Status,
		Direction: dir,
		DirLabel:  attackDirLabel(dir),
		Tech:      tech,
		Evidence:  evidence,
		Severity:  techSeverity(tech),
	}
}

func splitHostPort(hp string) (host string, port int, err error) {
	if strings.HasPrefix(hp, "[") {
		i := strings.LastIndex(hp, "]:")
		if i < 0 {
			return hp, 0, fmt.Errorf("no port")
		}
		p, e := strconv.Atoi(hp[i+2:])
		return strings.Trim(hp[:i+1], "[]"), p, e
	}
	i := strings.LastIndex(hp, ":")
	if i < 0 || strings.Contains(hp[:i], ":") {
		return hp, 0, fmt.Errorf("no port")
	}
	p, e := strconv.Atoi(hp[i+1:])
	return hp[:i], p, e
}

// peerIP returns a best-effort client IP for a recorded exchange. The recorder
// does not persist the peer address per exchange, so this returns the host's
// IP when the URL host is an IP literal, otherwise the host name is empty.
func peerIP(rawURL, host string) string {
	hp := host
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		hp = u.Host
	}
	if h, _, err := splitHostPort(hp); err == nil {
		hp = h
	}
	hp = strings.Trim(hp, "[]")
	if ip := parseIP(hp); ip != "" {
		return ip
	}
	return ""
}

func parseIP(s string) string {
	if s == "" {
		return ""
	}
	if strings.Contains(s, ":") || strings.Count(s, ".") == 3 {
		return s
	}
	return ""
}

// techSeverity 按攻击定位给出默认严重度（用于排序与高亮）。
func techSeverity(tech string) string {
	switch tech {
	case "SQL 注入", "命令注入", "反序列化", "表达式注入", "文件上传", "路径穿越":
		return "critical"
	case "口令爆破", "SSRF", "XSS":
		return "high"
	case "目录/文件探测", "敏感信息探测", "扫描探测":
		return "medium"
	}
	return "low"
}

// Snapshot 生成大屏需要的完整快照。
type ERSnapshot struct {
	GeneratedAt  int64             `json:"generated_at"`
	Coverage     ERCoverage        `json:"coverage"`
	Summary      ERSummary         `json:"summary"`
	Targets      []AttackTarget    `json:"targets"`
	Sources      []AttackSource    `json:"sources"`
	Recent       []AttackEvent     `json:"recent"`
	Timeline     []ERTimelinePoint `json:"timeline"`
	Findings     []ERFinding       `json:"findings"`
	Tasks        []ERTask          `json:"tasks"`
	AttackDirs   []ERBucket        `json:"attack_dirs"`
	ResponseMode string            `json:"response_mode"`
}

// ERCoverage 说明数据来源的覆盖状态（大屏顶部状态条）。
type ERCoverage struct {
	TrafficEnabled  bool   `json:"traffic_enabled"`
	TrafficEvents   int    `json:"traffic_events"`
	TrackedIPs      int    `json:"tracked_ips"`
	UntrackedIPs    int    `json:"untracked_ips"`
	Findings        int    `json:"findings"`
	ActiveTasks     int    `json:"active_tasks"`
	LastEventTS     int64  `json:"last_event_ts"`
	Hint            string `json:"hint"`
}

// ERSummary 是大屏顶部 KPI。
type ERSummary struct {
	Events          int64 `json:"events"`
	Sources         int   `json:"sources"`
	Targets         int   `json:"targets"`
	Escalated       int   `json:"escalated"`
	Critical        int   `json:"critical"`
	High            int   `json:"high"`
	UntrackedEvents int   `json:"untracked_events"`
	ActiveTasks     int   `json:"active_tasks"`
	Findings        int   `json:"findings"`
}

// ERTimelinePoint 是时间线桶（按分钟）。
type ERTimelinePoint struct {
	TS     int64  `json:"ts"`
	Label  string `json:"label"`
	Total  int    `json:"total"`
	Critical int  `json:"critical"`
	High   int    `json:"high"`
}

// ERBucket 是方向/技术分布桶。
type ERBucket struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// ERFinding 是"攻击定位"的依据（漏洞条目）。
type ERFinding struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Severity  string `json:"severity"`
	Status    string `json:"status"`
	Target    string `json:"target"`
	VulnClass string `json:"vulnclass"`
	TaskID    string `json:"task_id,omitempty"`
	CreatedAt string `json:"created_at"`
}

// ERTask 是受影响任务（处置依据）。
type ERTask struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	LastAct  int64  `json:"last_activity"`
	Goal     string `json:"goal,omitempty"`
	Events   int    `json:"events"`
	Finding  int    `json:"findings"`
	Control  string `json:"control"` // running|paused|done|failed
}

// Snapshot 汇总当前态势。trafficTotal/engine 数据由 server 侧注入。
func (e *EREngine) Snapshot(tr *traffic.Traffic) (*ERSnapshot, error) {
	out := &ERSnapshot{GeneratedAt: time.Now().Unix(), ResponseMode: "monitor"}
	e.mu.RLock()
	events := make([]*erEvent, len(e.events))
	copy(events, e.events)
	notes := map[string]string{}
	for k, v := range e.notes {
		notes[k] = v
	}
	e.mu.RUnlock()

	// 回填历史事件（traffic SQLite 索引）与实时事件合并去重，按时间倒序。
	hist, err := loadTrafficEvents(tr)
	if err != nil {
		return nil, err
	}
	all := mergeEvents(hist, events)

	// 聚合：按目标与按源。
	targetMap := map[string]*AttackTarget{}
	sourceMap := map[string]*AttackSource{}
	for _, ev := range all {
		t := targetMap[ev.Target]
		if t == nil {
			t = &AttackTarget{Target: ev.Target, TargetIP: ev.SourceIP, Host: ev.Target, Directions: map[string]int{}}
			targetMap[ev.Target] = t
		}
		if ev.TS > 0 {
			if t.LastTS == 0 || ev.TS > t.LastTS {
				t.LastTS = ev.TS
			}
			if t.FirstTS == 0 || ev.TS < t.FirstTS {
				t.FirstTS = ev.TS
			}
		}
		t.EventCount++
		t.Directions[ev.Direction]++
		if sevRank(ev.Severity) > sevRank(t.MaxSeverity) {
			t.MaxSeverity = ev.Severity
		}
	}
	// 源聚合
	for _, ev := range all {
		src := ev.SourceIP
		if src == "" {
			src = "unknown"
		}
		s := sourceMap[src]
		if s == nil {
			s = &AttackSource{IP: src, Directions: map[string]int{}, Techniques: map[string]int{}}
			sourceMap[src] = s
		}
		s.EventCount++
		if ev.TS > s.LastTS {
			s.LastTS = ev.TS
		}
		if s.FirstTS == 0 || ev.TS < s.FirstTS {
			s.FirstTS = ev.TS
		}
		if sevRank(ev.Severity) > sevRank(s.MaxSeverity) {
			s.MaxSeverity = ev.Severity
		}
		s.Directions[ev.Direction]++
		s.Techniques[ev.Tech]++
		s.Targets = appendUnique(s.Targets, ev.Target)
	}
	_ = notes

	now := time.Now().Unix()
	for _, t := range targetMap {
		// 目标是否在受管资产清单里（有资产 = tracked；否则 untracked）
		t.Untracked = !e.targetTracked(t.Target)
		t.Status = targetStatus(t.LastTS, now, t.EventCount)
		t.Sources = e.sourcesForTarget(all, t.Target)
		t.SourceCount = len(t.Sources)
		t.Escalated = t.Status == "active" && (t.MaxSeverity == "critical" || t.MaxSeverity == "high")
	}
	for _, s := range sourceMap {
		s.Status = sourceStatus(s.LastTS, now, s.MaxSeverity)
		s.Blocked = notes["block:"+s.IP] != ""
		s.Note = notes["note:"+s.IP]
	}

	// 排序输出
	targets := make([]AttackTarget, 0, len(targetMap))
	for _, t := range targetMap {
		targets = append(targets, *t)
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].EventCount != targets[j].EventCount {
			return targets[i].EventCount > targets[j].EventCount
		}
		return targets[i].LastTS > targets[j].LastTS
	})
	sources := make([]AttackSource, 0, len(sourceMap))
	for _, s := range sourceMap {
		sources = append(sources, *s)
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].EventCount != sources[j].EventCount {
			return sources[i].EventCount > sources[j].EventCount
		}
		return sources[i].LastTS > sources[j].LastTS
	})

	recent := make([]AttackEvent, 0, 60)
	for i := len(all) - 1; i >= 0 && len(recent) < 60; i-- {
		recent = append(recent, all[i].AttackEvent)
	}

	// 汇总
	sum := ERSummary{Events: int64(len(all)), Sources: len(sources), Targets: len(targets)}
	for _, t := range targets {
		if t.Escalated {
			sum.Escalated++
		}
		if t.Untracked {
			sum.UntrackedEvents += t.EventCount
		}
		if t.MaxSeverity == "critical" {
			sum.Critical++
		}
		if t.MaxSeverity == "high" {
			sum.High++
		}
	}
	out.Summary = sum
	out.Targets = targets
	out.Sources = sources
	out.Recent = recent
	out.Timeline = buildTimeline(all, now)
	out.AttackDirs = dirBuckets(all)
	return out, nil
}

func mergeEvents(hist []*erEvent, live []*erEvent) []*erEvent {
	seen := map[string]struct{}{}
	out := make([]*erEvent, 0, len(hist)+len(live))
	for _, e := range hist {
		if _, ok := seen[e.ID]; ok {
			continue
		}
		seen[e.ID] = struct{}{}
		out = append(out, e)
	}
	for _, e := range live {
		if _, ok := seen[e.ID]; ok {
			continue
		}
		seen[e.ID] = struct{}{}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out
}

func sevRank(s string) int {
	switch s {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	}
	return 0
}

func targetStatus(lastTS, now int64, count int) string {
	if lastTS == 0 {
		return "normal"
	}
	age := now - lastTS
	switch {
	case age <= 120:
		return "active"
	case age <= 900:
		return "cooling"
	}
	return "normal"
}

func sourceStatus(lastTS, now int64, sev string) string {
	if lastTS == 0 {
		return "bg"
	}
	age := now - lastTS
	if age <= 120 {
		return "active"
	}
	if age <= 900 || sev == "critical" || sev == "high" {
		return "watch"
	}
	return "bg"
}

func (e *EREngine) sourcesForTarget(all []*erEvent, target string) []AttackSource {
	m := map[string]*AttackSource{}
	for _, ev := range all {
		if ev.Target != target {
			continue
		}
		src := ev.SourceIP
		if src == "" {
			src = "unknown"
		}
		s := m[src]
		if s == nil {
			s = &AttackSource{IP: src, Directions: map[string]int{}, Techniques: map[string]int{}}
			m[src] = s
		}
		s.EventCount++
		if ev.TS > s.LastTS {
			s.LastTS = ev.TS
		}
		if sevRank(ev.Severity) > sevRank(s.MaxSeverity) {
			s.MaxSeverity = ev.Severity
		}
		s.Directions[ev.Direction]++
		s.Techniques[ev.Tech]++
	}
	out := make([]AttackSource, 0, len(m))
	for _, s := range m {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EventCount > out[j].EventCount })
	return out
}

func buildTimeline(all []*erEvent, now int64) []ERTimelinePoint {
	// 最近 30 分钟，按 1 分钟桶。
	buckets := map[int64]*ERTimelinePoint{}
	start := now - 30*60
	for _, ev := range all {
		if ev.TS < start || ev.TS > now+60 {
			continue
		}
		b := ev.TS / 60
		p := buckets[b]
		if p == nil {
			p = &ERTimelinePoint{TS: b * 60, Label: time.Unix(b*60, 0).Format("15:04")}
			buckets[b] = p
		}
		p.Total++
		if ev.Severity == "critical" {
			p.Critical++
		}
		if ev.Severity == "high" {
			p.High++
		}
	}
	out := make([]ERTimelinePoint, 0, len(buckets))
	for _, p := range buckets {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out
}

func dirBuckets(all []*erEvent) []ERBucket {
	m := map[string]int{}
	for _, ev := range all {
		m[ev.Direction]++
	}
	out := make([]ERBucket, 0, len(m))
	for k, v := range m {
		out = append(out, ERBucket{Key: k, Label: attackDirLabel(k), Count: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

func appendUnique(xs []string, v string) []string {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

// ---------- 历史事件加载（traffic SQLite） ----------

// loadTrafficEvents 读取录制索引中近期记录，转成攻击事件（补足重启前/缓冲前的事件）。
func loadTrafficEvents(tr *traffic.Traffic) ([]*erEvent, error) {
	if tr == nil {
		return nil, nil
	}
	rows, _, err := tr.Page("", "", "", 0, 800)
	if err != nil {
		return nil, err
	}
	// URL 分类不出的记录（多为 POST 表单）再按请求体补判一次：只取这些 id 的正文。
	var otherIDs []string
	for _, r := range rows {
		if dir, _, _ := classifyAttack(r.URL, nil); dir == attackDirOther {
			otherIDs = append(otherIDs, r.ID)
		}
	}
	bodies := map[string][]byte{}
	if len(otherIDs) > 0 {
		bodies = tr.RequestBodies(otherIDs)
	}
	out := make([]*erEvent, 0, len(rows))
	for _, r := range rows {
		dir, tech, evidence := classifyAttack(r.URL, bodies[r.ID])
		host := r.Host
		if u, err := url.Parse(r.URL); err == nil && u.Host != "" {
			host = u.Host
		}
		hostOnly, port := host, 0
		if h, p, err := splitHostPort(host); err == nil {
			hostOnly, port = h, p
		}
		target := hostOnly
		if port > 0 {
			target = hostOnly + ":" + strconv.Itoa(port)
		}
		path := r.Path
		if path == "" {
			path = "/"
		}
		ev := AttackEvent{
			ID:        r.ID,
			TS:        r.TS,
			SourceIP:  r.SourceIP,
			Target:    target,
			Method:    r.Method,
			Path:      path,
			Status:    r.Status,
			Direction: dir,
			DirLabel:  attackDirLabel(dir),
			Tech:      tech,
			Evidence:  evidence,
			Severity:  techSeverity(tech),
		}
		out = append(out, &erEvent{AttackEvent: ev})
	}
	return out, nil
}

// targetTracked 判断目标是否属于受管资产（IP 资产或已登记域名/URL）。
func (e *EREngine) targetTracked(target string) bool {
	e.mu.RLock()
	n := e.seenHost[target]
	e.mu.RUnlock()
	return n > 0
}

// ---------- 订阅 ----------

// Subscribe 返回事件通道与取消函数（SSE 用；慢消费者丢弃推送）。
func (e *EREngine) Subscribe() (chan AttackEvent, func()) {
	ch := make(chan AttackEvent, erSubBuffer)
	e.mu.Lock()
	e.subs[ch] = struct{}{}
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		delete(e.subs, ch)
		e.mu.Unlock()
	}
}

// AddNote 记录人工备注（例如封禁/误报标记）。
func (e *EREngine) AddNote(key, note string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notes[key] = note
}

// ---------- 数据聚合（资产/发现/任务） ----------

// ERData 是 server 侧注入只读数据（由 manager 提供）。
type ERData struct {
	Assets   []*db.Asset
	Findings []*db.DBFinding
	Tasks    []*ERTask
}

// MergeData 把资产、发现、任务并入快照（补齐 coverage 与定位依据）。
func (s *ERSnapshot) MergeData(d *ERData) {
	if d == nil {
		return
	}
	// 资产：受管 IP / 域名 → coverage.tracked / untracked
	tracked := map[string]bool{}
	for _, a := range d.Assets {
		if a == nil {
			continue
		}
		if a.IP != "" {
			tracked[a.IP] = true
		}
		if a.Domain != "" {
			tracked[a.Domain] = true
		}
		if a.URL != "" {
			if u, err := url.Parse(a.URL); err == nil && u.Host != "" {
				tracked[u.Host] = true
				tracked[u.Hostname()] = true
			}
		}
	}
	for i := range s.Targets {
		host := s.Targets[i].Target
		if h, _, err := splitHostPort(host); err == nil {
			host = h
		}
		s.Targets[i].Untracked = !tracked[host] && !tracked[s.Targets[i].Target]
	}
	trackedN, untrackedN := 0, 0
	untrackedEvents := 0
	for _, t := range s.Targets {
		if t.Untracked {
			untrackedN++
			untrackedEvents += t.EventCount
		} else {
			trackedN++
		}
	}
	s.Coverage.TrackedIPs = trackedN
	s.Coverage.UntrackedIPs = untrackedN
	s.Summary.UntrackedEvents = untrackedEvents

	// 发现：作为攻击定位依据，并回填到目标卡片。
	findings := make([]ERFinding, 0, len(d.Findings))
	byTarget := map[string]int{}
	for _, fd := range d.Findings {
		target := ""
		if fd.TaskID != nil {
			// 发现本身不带目标字段；用任务 scope 里的域名/IP 近似（若有）
		}
		ef := ERFinding{
			ID:        strconv.FormatInt(fd.ID, 10),
			Name:      firstNonEmpty(fd.Name, fd.VulnClass),
			Severity:  fd.Severity,
			Status:    fd.Status,
			Target:    target,
			VulnClass: fd.VulnClass,
			CreatedAt: fd.CreatedAt.Format(time.RFC3339),
		}
		if fd.TaskID != nil {
			ef.TaskID = strconv.FormatInt(*fd.TaskID, 10)
		}
		findings = append(findings, ef)
		byTarget[target]++
	}
	for i := range s.Targets {
		s.Targets[i].Findings = byTarget[s.Targets[i].Target]
	}
	s.Findings = findings
	s.Coverage.Findings = len(findings)
	s.Summary.Findings = len(findings)

	if d.Tasks != nil {
		out := make([]ERTask, 0, len(d.Tasks))
		for _, t := range d.Tasks {
			if t != nil {
				out = append(out, *t)
			}
		}
		s.Tasks = out
	}
	s.Summary.ActiveTasks = len(s.Tasks)
}

// ---------- HTTP ----------

// getEmergencyResponse 返回应急响应大屏快照（GET /api/emergency/response）。
func (s *Server) getEmergencyResponse(w http.ResponseWriter, r *http.Request) {
	er := s.erEngine()
	if er == nil {
		writeJSON(w, 200, emptyERSnapshot())
		return
	}
	tr := s.m.Traffic()
	snap, err := er.Snapshot(tr)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// 注入只读聚合数据
	data := s.collectERData()
	snap.MergeData(data)
	// coverage
	snap.Coverage.TrafficEnabled = s.m.TrafficEnabled()
	snap.Coverage.TrafficEvents = len(snap.Recent)
	snap.Coverage.LastEventTS = 0
	if len(snap.Recent) > 0 {
		snap.Coverage.LastEventTS = snap.Recent[0].TS
	}
	snap.Coverage.ActiveTasks = len(data.Tasks)
	if !snap.Coverage.TrafficEnabled {
		snap.Coverage.Hint = "流量录制未开启：开启「系统配置 → 流量捕获」后，代理流量将实时进入应急响应大屏"
	}
	writeJSON(w, 200, snap)
}

func emptyERSnapshot() *ERSnapshot {
	return &ERSnapshot{
		GeneratedAt: time.Now().Unix(),
		Targets:     []AttackTarget{},
		Sources:     []AttackSource{},
		Recent:      []AttackEvent{},
		Timeline:    []ERTimelinePoint{},
		Findings:    []ERFinding{},
		Tasks:       []ERTask{},
		AttackDirs:  []ERBucket{},
	}
}

// collectERData 收集资产/发现/任务（只读，失败降级为空）。
func (s *Server) collectERData() *ERData {
	d := &ERData{}
	if s.m == nil || s.m.pg == nil {
		return d
	}
	pg := s.m.pg
	if as := s.m.Assets(); as != nil {
		// 受控资产判定要覆盖 IP / 根域 / 子域 / 服务（只取 ip 会误报“未受控”）。
		for _, typ := range []string{"ip", "root_domain", "subdomain", "service"} {
			if assets, err := as.QueryByType(typ, 2000, 0); err == nil {
				d.Assets = append(d.Assets, assets...)
			}
		}
	}
	// 发现（列表，最近 500 条）
	if fs, err := pg.ListFindings(500); err == nil {
		d.Findings = fs
	}
	// 任务：优先活跃（运行/暂停/排队），其余按 id 倒序取最近 30 个。
	live := s.m.List()
	seen := map[string]bool{}
	add := func(t *Task) {
		if t == nil || seen[t.ID] {
			return
		}
		seen[t.ID] = true
		status := s.resolvedTaskStatus(t)
		if status != "running" && status != "paused" && status != "queued" {
			return
		}
		d.Tasks = append(d.Tasks, &ERTask{
			ID:      t.ID,
			Name:    firstNonEmpty(t.Name, t.Description),
			Status:  status,
			Control: status,
		})
	}
	for _, t := range live {
		add(t)
	}
	sort.Slice(d.Tasks, func(i, j int) bool { return d.Tasks[i].ID < d.Tasks[j].ID })
	return d
}

// registerER 在 mux 上注册应急响应路由。
func (s *Server) registerER(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/emergency/response", s.getEmergencyResponse)
	mux.HandleFunc("GET /api/emergency/stream", s.erStream)
	mux.HandleFunc("POST /api/emergency/note", s.erNote)
	mux.HandleFunc("POST /api/emergency/action", s.erAction)
}

// erEngine 返回应急响应引擎：优先 Manager 的共享实例（录制钩子写入的那个），
// 没有 Manager（单测/降级）时懒初始化一个。
func (s *Server) erEngine() *EREngine {
	if s.m != nil && s.m.er != nil {
		return s.m.er
	}
	s.erOnce.Do(func() {
		if s.er == nil {
			s.er = NewEREngine()
		}
	})
	return s.er
}

// erStream 是应急响应事件流（SSE）。历史事件先回放，随后实时推送。
func (s *Server) erStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	er := s.erEngine()
	if er == nil {
		writeErr(w, 500, "er engine unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	ch, cancel := er.Subscribe()
	defer cancel()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			b, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: attack\ndata: %s\n\n", b)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// erNote 记录对某个源 IP 的人工备注（封禁标记/误报说明）。
func (s *Server) erNote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key  string `json:"key"`
		Note string `json:"note"`
		Kind string `json:"kind"` // block|note
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.Key == "" {
		writeErr(w, 400, "key required")
		return
	}
	er := s.erEngine()
	if er == nil {
		writeErr(w, 503, "er engine unavailable")
		return
	}
	kind := req.Kind
	if kind == "" {
		kind = "note"
	}
	er.AddNote(kind+":"+req.Key, req.Note)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// erAction 是对突发态势的处置动作（目前支持：暂停/恢复受影响任务、标记封禁）。
func (s *Server) erAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // pause_task|resume_task|block_source
		TaskID string `json:"task_id,omitempty"`
		Source string `json:"source,omitempty"`
		Note   string `json:"note,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	switch req.Action {
	case "pause_task", "resume_task":
		if req.TaskID == "" {
			writeErr(w, 400, "task_id required")
			return
		}
		t, ok := s.m.Task(req.TaskID)
		if !ok {
			writeErr(w, 404, "task not found")
			return
		}
		action := "pause"
		if req.Action == "resume_task" {
			action = "resume"
		}
		if _, err := s.applyTaskControl(t, action); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "action": req.Action, "task_id": req.TaskID})
	case "block_source":
		if req.Source == "" {
			writeErr(w, 400, "source required")
			return
		}
		s.erEngine().AddNote("block:"+req.Source, firstNonEmpty(req.Note, "已标记封禁"))
		writeJSON(w, 200, map[string]any{"ok": true, "action": req.Action, "source": req.Source})
	default:
		writeErr(w, 400, "unknown action")
	}
}
