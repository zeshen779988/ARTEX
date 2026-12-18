// company_icp.go 实现「公司资产 → ICP 查询」：输入公司名 / 域名 / 备案号，
// 汇总备案主体、官方网站与已解析域名，并支持一键同步企业 + 域名 + IP 到资产库。
//
// 数据来源（全部为公开查询/OSINT，且只调用固定第三方域名，不接收用户可控 URL）：
//   - apihz.cn 离线 ICP 备案库：域名 → 主体、备案号、性质、审核时间；
//   - DuckDuckGo / Bing HTML 搜索：公司名 → 官网候选域名；
//   - subdomain.center、hackertarget：被动子域名与解析记录；
//   - 本地资产库 + 系统 DNS 解析：已经掌握/可解析的域名。
//
// 操作者禁区（.gov.cn / .gov / .mil.cn 等）：查询侧直接跳过，不解析、不请求；
// 同步侧拒绝入库，确保公司资产功能不会对政府目标发起任何动作。
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/idna"

	"github.com/Autumn-27/artex/db"
)

const (
	settingICPAPIID  = "company_icp.apihz_id"
	settingICPAPIKey = "company_icp.apihz_key"

	icpAPIEndpoint = "https://cn.apihz.cn/api/wangzhan/icp.php"
	icpDefaultID   = "88888888"
	icpDefaultKey  = "88888888"

	icpMaxDomains       = 400
	icpResolveCap       = 320
	icpMaxPerRoot       = 160
	icpMaxIPsPerDomain  = 64
	icpMaxTotalIPs      = 2000
	icpResolveParallel  = 32
	icpResolveTimeout   = 4 * time.Second
	icpSearchHitCap     = 8
	icpCandidateRootCap = 6
	icpExpandRootCap    = 3
	icpHTTPTimeout      = 30 * time.Second
	icpUserAgent        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

// =====================================================================
// 类型
// =====================================================================

type icpRecord struct {
	Unit      string `json:"unit"`
	ICP       string `json:"icp"`
	Nature    string `json:"nature"`
	Domain    string `json:"domain"`
	SiteName  string `json:"site_name,omitempty"`
	AuditTime string `json:"audit_time,omitempty"`
	Source    string `json:"source"`
}

type icpDomain struct {
	Domain   string   `json:"domain"`
	IPs      []string `json:"ips"`
	Sources  []string `json:"sources"`
	Existing bool     `json:"existing"`
	Root     string   `json:"root"`
}

type icpQueryResult struct {
	Query           string      `json:"query"`
	Mode            string      `json:"mode"`
	Company         string      `json:"company"`
	SearchedCompany string      `json:"searched_company,omitempty"`
	Records         []icpRecord `json:"records"`
	Domains         []icpDomain `json:"domains"`
	IPCount         int         `json:"ip_count"`
	Warnings        []string    `json:"warnings"`
	ElapsedMs       int64       `json:"elapsed_ms"`
	// Sync is set when the query result was automatically written into the asset
	// inventory (the default). Existing flags on Domains are refreshed to reflect
	// what actually landed.
	Sync *icpSyncSummary `json:"sync,omitempty"`
	// syncExcludeRoots keeps roots whose ICP record belongs to a different legal
	// entity than the selected company out of the automatic sync. They stay in
	// Domains for display/manual selection; this field is never serialized.
	syncExcludeRoots map[string]bool
}

type icpRateLimitError struct{ msg string }

func (e *icpRateLimitError) Error() string { return e.msg }

type apihzICPResponse struct {
	Code   int    `json:"code"`
	Msg    string `json:"msg"`
	TD     string `json:"td"`
	Type   string `json:"type"`
	ICP    string `json:"icp"`
	Unit   string `json:"unit"`
	Domain string `json:"domain"`
	Time   string `json:"time"`
}

type icpSearchHit struct {
	URL    string
	Title  string
	Domain string
}

// =====================================================================
// 缓存：备案记录 + 搜索结果。用户反复查询同一目标时避免重复打第三方接口。
// =====================================================================

type icpCacheEntry struct {
	rec         *icpRecord
	errMsg      string
	rateLimited bool
	expires     time.Time
}

var icpRecordCache = struct {
	sync.Mutex
	m map[string]icpCacheEntry
}{m: map[string]icpCacheEntry{}}

func icpCacheGet(root string) (*icpRecord, error, bool) {
	icpRecordCache.Lock()
	defer icpRecordCache.Unlock()
	e, ok := icpRecordCache.m[root]
	if !ok {
		return nil, nil, false
	}
	if time.Now().After(e.expires) {
		delete(icpRecordCache.m, root)
		return nil, nil, false
	}
	if e.rateLimited {
		return nil, &icpRateLimitError{msg: e.errMsg}, true
	}
	if e.errMsg != "" {
		return nil, errors.New(e.errMsg), true
	}
	return e.rec, nil, true
}

func icpCachePut(root string, rec *icpRecord) {
	icpRecordCache.Lock()
	defer icpRecordCache.Unlock()
	if len(icpRecordCache.m) > 2000 {
		icpRecordCache.m = map[string]icpCacheEntry{}
	}
	icpRecordCache.m[root] = icpCacheEntry{rec: rec, expires: time.Now().Add(12 * time.Hour)}
}

func icpCachePutNegative(root string) {
	icpRecordCache.Lock()
	defer icpRecordCache.Unlock()
	if len(icpRecordCache.m) > 2000 {
		icpRecordCache.m = map[string]icpCacheEntry{}
	}
	icpRecordCache.m[root] = icpCacheEntry{expires: time.Now().Add(10 * time.Minute)}
}

func icpCachePutRateLimit(root, msg string) {
	icpRecordCache.Lock()
	defer icpRecordCache.Unlock()
	if len(icpRecordCache.m) > 2000 {
		icpRecordCache.m = map[string]icpCacheEntry{}
	}
	icpRecordCache.m[root] = icpCacheEntry{
		errMsg: msg, rateLimited: true, expires: time.Now().Add(45 * time.Second),
	}
}

var icpSearchCache = struct {
	sync.Mutex
	m map[string]icpSearchCacheEntry
}{m: map[string]icpSearchCacheEntry{}}

type icpSearchCacheEntry struct {
	hits    []icpSearchHit
	expires time.Time
}

func icpSearchCacheGet(key string) ([]icpSearchHit, bool) {
	icpSearchCache.Lock()
	defer icpSearchCache.Unlock()
	e, ok := icpSearchCache.m[key]
	if !ok {
		return nil, false
	}
	if time.Now().After(e.expires) {
		delete(icpSearchCache.m, key)
		return nil, false
	}
	return e.hits, true
}

func icpSearchCachePut(key string, hits []icpSearchHit) {
	icpSearchCache.Lock()
	defer icpSearchCache.Unlock()
	if len(icpSearchCache.m) > 500 {
		icpSearchCache.m = map[string]icpSearchCacheEntry{}
	}
	icpSearchCache.m[key] = icpSearchCacheEntry{hits: hits, expires: time.Now().Add(10 * time.Minute)}
}

// =====================================================================
// 路由处理
// =====================================================================

func (s *Server) icpAPICredentials() (id, key string) {
	id, key = icpDefaultID, icpDefaultKey
	if v, ok, _ := s.m.pg.GetSetting(settingICPAPIID); ok && strings.TrimSpace(v) != "" {
		id = strings.TrimSpace(v)
	}
	if v, ok, _ := s.m.pg.GetSetting(settingICPAPIKey); ok && strings.TrimSpace(v) != "" {
		key = strings.TrimSpace(v)
	}
	return id, key
}

func (s *Server) icpHTTPClient() *http.Client {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if gp := strings.TrimSpace(s.m.GlobalProxy()); gp != "" {
		if u, err := url.Parse(gp); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	client := &http.Client{Timeout: icpHTTPTimeout, Transport: transport}
	// 固定第三方接口可能被劫持/配置错误地 302 到内网或政府站点；重定向目标
	// 同样必须过禁区与内网地址校验，否则这条路径就是 SSRF 与边界绕过。
	client.CheckRedirect = icpCheckRedirect
	return client
}

// icpCheckRedirect gates every redirect hop of the fixed ICP/search endpoints.
// It blocks the operator's government boundary and loopback/private/link-local
// targets (a 302 must never turn the backend into an SSRF pivot).
func icpCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	redirectHost := req.URL.Hostname()
	if isForbiddenHost(redirectHost) {
		return fmt.Errorf("redirect to forbidden host blocked: %s", redirectHost)
	}
	if ip := net.ParseIP(redirectHost); ip != nil &&
		(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
		return fmt.Errorf("redirect to internal address blocked: %s", redirectHost)
	}
	lowerHost := strings.ToLower(redirectHost)
	if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".local") {
		return fmt.Errorf("redirect to internal host blocked: %s", redirectHost)
	}
	return nil
}

// GET /api/company/icp/settings — 永不回显密钥本体。
func (s *Server) getICPSettings(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	id, key := s.icpAPICredentials()
	writeJSON(w, 200, map[string]any{
		"apihz_id":       id,
		"apihz_key_set":  strings.TrimSpace(key) != "",
		"using_defaults": id == icpDefaultID && key == icpDefaultKey,
		"provider":       "apihz.cn",
	})
}

// PUT /api/company/icp/settings — 指针字段：null=不改，""=回退默认共享额度。
func (s *Server) putICPSettings(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var body struct {
		ID  *string `json:"apihz_id"`
		Key *string `json:"apihz_key"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	if body.ID != nil {
		if err := s.m.pg.SetSetting(settingICPAPIID, strings.TrimSpace(*body.ID)); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	if body.Key != nil {
		if err := s.m.pg.SetSetting(settingICPAPIKey, strings.TrimSpace(*body.Key)); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	icpRecordCache.Lock()
	icpRecordCache.m = map[string]icpCacheEntry{}
	icpRecordCache.Unlock()
	s.getICPSettings(w, r)
}

// POST /api/company/icp/query
func (s *Server) queryICP(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var body struct {
		Query    string `json:"query"`
		AutoSync *bool  `json:"auto_sync"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	query := strings.TrimSpace(body.Query)
	if query == "" {
		writeErr(w, 400, "请输入公司名称、域名或 ICP 备案号")
		return
	}
	if utf8.RuneCountInString(query) > 200 {
		writeErr(w, 400, "查询内容过长（最多 200 个字符）")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 85*time.Second)
	defer cancel()
	client := s.icpHTTPClient()
	result := s.runICPQuery(ctx, client, query)
	// 默认“查询即入库”：auto_sync=false 仅用于预览/调试。
	if body.AutoSync == nil || *body.AutoSync {
		s.autoSyncICPResult(result)
	}
	writeJSON(w, 200, result)
}

// autoSyncTarget picks the company name, ICP code and sync inputs from a query
// result. Domain queries fall back to the queried registrable domain so a query
// without an ICP record still creates a sensible company.
func autoSyncTarget(res *icpQueryResult) (company, icp string, domains []icpSyncDomainInput) {
	if res == nil || len(res.Domains) == 0 {
		return "", "", nil
	}
	company = strings.TrimSpace(res.Company)
	if company == "" {
		if res.Mode == "domain" || res.Mode == "ip" {
			company = res.Domains[0].Root
		} else {
			company = strings.TrimSpace(res.Query)
		}
	}
	if len(res.Records) > 0 {
		icp = strings.TrimSpace(res.Records[0].ICP)
	}
	if icp == "" && res.Mode == "icp" {
		icp = strings.TrimSpace(res.Query)
	}
	domains = make([]icpSyncDomainInput, 0, len(res.Domains))
	for _, item := range res.Domains {
		if res.syncExcludeRoots[item.Root] {
			continue
		}
		domains = append(domains, icpSyncDomainInput{Domain: item.Domain, IPs: item.IPs})
	}
	return company, icp, domains
}

// autoSyncICPResult writes the query result into companies/assets immediately.
// Sync failures are reported as query warnings; they never fail the query itself.
func (s *Server) autoSyncICPResult(res *icpQueryResult) {
	if res == nil || len(res.Domains) == 0 {
		return
	}
	company, icp, domains := autoSyncTarget(res)
	if company == "" || len(domains) == 0 {
		return
	}
	summary, err := s.applyICPSync(company, icp, domains)
	if err != nil {
		res.Warnings = append(res.Warnings, "自动入库失败: "+err.Error())
		return
	}
	res.Sync = summary
	failed := map[string]bool{}
	for _, domain := range summary.FailedDomains {
		failed[domain] = true
	}
	for i := range res.Domains {
		if !failed[res.Domains[i].Domain] {
			res.Domains[i].Existing = true
		}
	}
}

type icpSyncScopeSummary struct {
	Added   int      `json:"added"`
	Skipped int      `json:"skipped"`
	Invalid int      `json:"invalid"`
	Errors  []string `json:"errors"`
}

type icpSyncAssetSummary struct {
	RootDomain int `json:"root_domain"`
	Subdomain  int `json:"subdomain"`
	IP         int `json:"ip"`
}

// icpSyncSummary is shared by the explicit sync endpoint and the automatic
// sync that runs after every query. The field names match web ICPSyncResult.
type icpSyncSummary struct {
	CompanyID      int64               `json:"company_id"`
	Company        string              `json:"company"`
	CompanyCreated bool                `json:"company_created"`
	Scope          icpSyncScopeSummary `json:"scope"`
	Assets         icpSyncAssetSummary `json:"assets"`
	Warnings       []string            `json:"warnings"`
	Errors         []string            `json:"errors"`
	FailedDomains  []string            `json:"failed_domains"`
}

// icpSyncValidationError marks client-correctable sync input errors (HTTP 400)
// as opposed to storage failures.
type icpSyncValidationError struct{ msg string }

func (e *icpSyncValidationError) Error() string { return e.msg }

// POST /api/company/icp/sync
type icpSyncDomainInput struct {
	Domain string   `json:"domain"`
	IPs    []string `json:"ips"`
}

func (s *Server) syncICPAssets(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	var body struct {
		CompanyName string               `json:"company_name"`
		ICP         string               `json:"icp"`
		Domains     []icpSyncDomainInput `json:"domains"`
	}
	// 与其它企业变更接口一致：2MB 正文上限，避免无界请求体。
	if !decodeCompanyMutationRequest(w, r, &body) {
		return
	}
	summary, err := s.applyICPSync(body.CompanyName, body.ICP, body.Domains)
	if err != nil {
		var validation *icpSyncValidationError
		if errors.As(err, &validation) {
			writeErr(w, 400, validation.Error())
			return
		}
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, summary)
}

// applyICPSync creates/updates the company, writes its scope rules and upserts
// every selected domain/IP. It is called by the explicit sync endpoint and by
// the automatic sync after an ICP query, so both paths share one implementation.
func (s *Server) applyICPSync(companyName, icp string, domains []icpSyncDomainInput) (*icpSyncSummary, error) {
	as := s.assetStore()
	cs := s.companyStore()
	if as == nil || cs == nil {
		return nil, errors.New("database unavailable")
	}
	companyName = strings.TrimSpace(companyName)
	if companyName == "" {
		return nil, &icpSyncValidationError{msg: "企业名称不能为空"}
	}
	if utf8.RuneCountInString(companyName) > 200 {
		return nil, &icpSyncValidationError{msg: "企业名称过长（最多 200 个字符）"}
	}
	if len(domains) == 0 {
		return nil, &icpSyncValidationError{msg: "请至少选择一个要同步的域名"}
	}
	if len(domains) > 500 {
		return nil, &icpSyncValidationError{msg: "单次最多同步 500 个域名"}
	}

	icp = strings.TrimSpace(icp)
	normalizedICP := db.NormalizeICP(icp)
	warnings := []string{}
	assetErrs := []string{}
	failedDomains := []string{}
	perDomainIPCapWarned := false
	totalIPCapWarned := false
	failedSet := map[string]bool{}
	markFailed := func(domain string) {
		if domain == "" || failedSet[domain] {
			return
		}
		failedSet[domain] = true
		failedDomains = append(failedDomains, domain)
	}
	rootSet := map[string]bool{}

	type prepared struct {
		domain string
		root   string
		ips    []string
	}
	preparedDomains := make([]prepared, 0, len(domains))
	seenDomain := map[string]bool{}
	for _, item := range domains {
		host := normalizeICPInputHost(item.Domain)
		if host == "" {
			continue
		}
		if isForbiddenHost(host) {
			warnings = append(warnings, "已跳过操作者禁区内的政府域名: "+host)
			continue
		}
		if seenDomain[host] {
			continue
		}
		seenDomain[host] = true
		root, _ := db.RootDomain(host)
		if root == "" {
			root = host
		}
		rootSet[root] = true
		ips := normalizeIPList(item.IPs)
		if len(ips) > icpMaxIPsPerDomain {
			ips = ips[:icpMaxIPsPerDomain]
			if !perDomainIPCapWarned {
				warnings = append(warnings, fmt.Sprintf("部分域名的解析 IP 超过单域上限 %d 个，已截断。", icpMaxIPsPerDomain))
				perDomainIPCapWarned = true
			}
		}
		preparedDomains = append(preparedDomains, prepared{domain: host, root: root, ips: ips})
	}
	if len(preparedDomains) == 0 {
		return nil, &icpSyncValidationError{msg: "没有可同步的有效域名"}
	}

	companyID, companyCreated, err := cs.UpsertCompany(companyName, "")
	if err != nil {
		return nil, fmt.Errorf("企业写入失败: %w", err)
	}

	scopeInputs := make([]db.ScopeInput, 0, len(rootSet)+1)
	roots := make([]string, 0, len(rootSet))
	for root := range rootSet {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	for _, root := range roots {
		scopeInputs = append(scopeInputs, db.ScopeInput{Kind: "domain", Value: root})
	}
	if normalizedICP != "" {
		scopeInputs = append(scopeInputs, db.ScopeInput{Kind: "icp", Value: normalizedICP})
	}
	scopeAdded, scopeSkipped, scopeInvalid, scopeErrs, scopeErr := cs.AddScopeInputsChecked(
		companyID, scopeInputs, "icp-query",
	)
	if scopeErr != nil {
		warnings = append(warnings, "企业范围写入失败: "+scopeErr.Error())
	}
	if scopeErrs == nil {
		scopeErrs = []string{}
	}

	counts := map[string]int{"root_domain": 0, "subdomain": 0, "ip": 0}
	ipSeen := map[string]bool{}
	rootSynced := map[string]bool{}
	for _, item := range preparedDomains {
		isRoot := item.domain == item.root
		if isRoot {
			if _, err := as.UpsertRootDomain(db.UpsertRootDomainReq{Domain: item.domain, ICP: icp}); err != nil {
				assetErrs = append(assetErrs, "根域名 "+item.domain+": "+err.Error())
				markFailed(item.domain)
				continue
			}
			rootSynced[item.domain] = true
			counts["root_domain"]++
		} else {
			v4, v6 := splitIPFamilies(item.ips)
			var upsertErr error
			switch {
			case len(v4) > 0 && len(v6) > 0:
				_, upsertErr = as.UpsertSubdomain(db.UpsertSubdomainReq{
					Domain: item.domain, RecordType: "A", RecordValue: v4, ICP: icp,
				})
				if upsertErr == nil {
					_, upsertErr = as.UpsertSubdomain(db.UpsertSubdomainReq{
						Domain: item.domain, RecordType: "AAAA", RecordValue: v6, ICP: icp,
					})
				}
			case len(v6) > 0:
				_, upsertErr = as.UpsertSubdomain(db.UpsertSubdomainReq{
					Domain: item.domain, RecordType: "AAAA", RecordValue: v6, ICP: icp,
				})
			case len(v4) > 0:
				_, upsertErr = as.UpsertSubdomain(db.UpsertSubdomainReq{
					Domain: item.domain, RecordType: "A", RecordValue: v4, ICP: icp,
				})
			default:
				_, upsertErr = as.UpsertSubdomain(db.UpsertSubdomainReq{Domain: item.domain, ICP: icp})
			}
			if upsertErr != nil {
				assetErrs = append(assetErrs, "子域名 "+item.domain+": "+upsertErr.Error())
				markFailed(item.domain)
				continue
			}
			counts["subdomain"]++
		}
		for _, ip := range item.ips {
			if ipSeen[ip] {
				continue
			}
			if len(ipSeen) >= icpMaxTotalIPs {
				if !totalIPCapWarned {
					warnings = append(warnings, fmt.Sprintf("本次同步的唯一 IP 超过上限 %d 个，超出部分已截断。", icpMaxTotalIPs))
					totalIPCapWarned = true
				}
				break
			}
			ipSeen[ip] = true
			if _, err := as.UpsertIP(db.UpsertIPReq{IP: ip, BoundDomains: []string{item.domain}}); err != nil {
				assetErrs = append(assetErrs, "IP "+ip+": "+err.Error())
				markFailed(item.domain)
				continue
			}
			counts["ip"]++
		}
	}

	// 只勾选了子域名时，根域名也要显式入库（scope 已包含它）。
	for _, root := range roots {
		if rootSynced[root] {
			continue
		}
		if _, err := as.UpsertRootDomain(db.UpsertRootDomainReq{Domain: root, ICP: icp}); err != nil {
			assetErrs = append(assetErrs, "根域名 "+root+": "+err.Error())
			markFailed(root)
			continue
		}
		counts["root_domain"]++
	}

	// 新增资产在 Upsert 时已按现有 scope 解析归属；只有新增了范围规则才需要
	// 全表重算。默认“查询即入库”下反复查询同一目标不应触发全表重建。
	if scopeAdded > 0 {
		if err := cs.RecomputeAttribution(); err != nil {
			warnings = append(warnings, "企业归属重算失败: "+err.Error())
		}
	}

	return &icpSyncSummary{
		CompanyID:      companyID,
		Company:        companyName,
		CompanyCreated: companyCreated,
		Scope: icpSyncScopeSummary{
			Added:   scopeAdded,
			Skipped: scopeSkipped,
			Invalid: scopeInvalid,
			Errors:  scopeErrs,
		},
		Assets: icpSyncAssetSummary{
			RootDomain: counts["root_domain"],
			Subdomain:  counts["subdomain"],
			IP:         counts["ip"],
		},
		Warnings:      warnings,
		Errors:        assetErrs,
		FailedDomains: failedDomains,
	}, nil
}

// =====================================================================
// 查询主流程
// =====================================================================

func (s *Server) runICPQuery(ctx context.Context, client *http.Client, query string) *icpQueryResult {
	start := time.Now()
	res := &icpQueryResult{
		Query: query, Records: []icpRecord{}, Domains: []icpDomain{}, Warnings: []string{},
	}
	warn := &icpWarningList{res: res}

	mode := classifyICPQuery(query)
	res.Mode = mode
	acc := newICPHostSet()

	switch mode {
	case "domain":
		s.runICPDomainMode(ctx, client, res, warn, acc, query)
	case "icp":
		s.runICPCodeMode(ctx, client, res, warn, acc, query)
	case "ip":
		warn.add("ICP 查询面向域名与公司主体，不支持直接查询 IP。请改成公司名称或域名。")
	default:
		s.runICPCompanyMode(ctx, client, res, warn, acc, query)
	}

	existing := map[string]bool{}
	s.finalizeICPDomains(ctx, res, acc, existing)
	res.ElapsedMs = time.Since(start).Milliseconds()
	return res
}

func classifyICPQuery(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return "company"
	}
	hasSpace := strings.IndexFunc(q, unicode.IsSpace) >= 0
	hasDot := strings.ContainsAny(q, ".．。")
	lower := strings.ToLower(q)
	if !hasDot && (strings.Contains(lower, "icp") || strings.Contains(q, "备案")) {
		return "icp"
	}
	if !hasSpace {
		if rule, err := db.ParseScopeLine(q); err == nil {
			switch rule.Kind {
			case "domain":
				return "domain"
			case "ip", "cidr":
				return "ip"
			}
		}
		if host := hostFromICPInput(q); host != "" && strings.Contains(host, ".") && validICPHost(host) {
			return "domain"
		}
	}
	return "company"
}

func (s *Server) runICPDomainMode(
	ctx context.Context, client *http.Client, res *icpQueryResult, warn *icpWarningList,
	acc *icpHostSet, query string,
) {
	host := hostFromICPInput(query)
	if host == "" {
		warn.add("无法从输入中解析出域名。")
		return
	}
	if net.ParseIP(host) != nil {
		warn.add("ICP 查询面向域名与公司主体，不支持直接查询 IP。")
		return
	}
	// 先做 UTS46 归一化（全角/表意句号 → "."）再做根域与禁区判定，
	// 否则 “example。gov。cn” 会绕过 isForbiddenHost 并触发对外查询。
	if normalized := normalizeICPInputHost(host); normalized != "" {
		host = normalized
	} else {
		warn.add("无法从输入中解析出有效域名。")
		return
	}
	root, _ := db.RootDomain(host)
	if root == "" {
		root = host
	}
	if isForbiddenHost(root) {
		warn.add("该目标属于操作者设定的禁区，已跳过所有外部查询。")
		return
	}
	res.Company = root

	rec, lookupErr := s.lookupICP(ctx, client, root)
	if lookupErr != nil {
		warn.add(icpLookupWarning(lookupErr))
	} else if rec != nil {
		res.Records = append(res.Records, *rec)
		if rec.Unit != "" {
			res.Company = rec.Unit
		}
	}

	rootSource := "输入域名"
	if rec != nil {
		rootSource = "ICP 备案"
	}
	acc.add(root, rootSource, nil, true)
	if host != root {
		acc.add(host, "输入域名", nil, true)
	}
	acc.add("www."+root, "DNS 探测", nil, false)
	s.gatherRootDomains(ctx, client, root, acc, warn)
}

func (s *Server) runICPCompanyMode(
	ctx context.Context, client *http.Client, res *icpQueryResult, warn *icpWarningList,
	acc *icpHostSet, query string,
) {
	res.Company = query
	res.SearchedCompany = query

	var localRoots []string
	localSet := map[string]bool{}
	if companies, err := s.companyStore().ListCompanies(); err == nil {
		for _, c := range companies {
			if !companyNameMatch(query, c.Name) {
				continue
			}
			if res.Company == query {
				res.Company = c.Name
			}
			for _, rule := range c.Scope {
				if rule.Kind == "domain" && rule.Domain != "" {
					localRoots = append(localRoots, rule.Domain)
					localSet[rule.Domain] = true
				}
			}
		}
	}

	hitRoots := make([]string, 0, 8)
	hitTitles := map[string][]string{}
	hitSeen := map[string]bool{}
	if hits, searchWarn := s.searchWeb(ctx, client, query+" 官网"); searchWarn != "" {
		warn.add(searchWarn)
	} else {
		for _, hit := range hits {
			if hit.Domain == "" || hitSeen[hit.Domain] || isForbiddenHost(hit.Domain) {
				continue
			}
			hitSeen[hit.Domain] = true
			hitRoots = append(hitRoots, hit.Domain)
			hitTitles[hit.Domain] = append(hitTitles[hit.Domain], hit.Title)
		}
	}

	candidates := make([]string, 0, icpCandidateRootCap)
	seenRoot := map[string]bool{}
	for _, root := range append(localRoots, hitRoots...) {
		if root == "" || seenRoot[root] || isForbiddenHost(root) {
			continue
		}
		seenRoot[root] = true
		candidates = append(candidates, root)
		if len(candidates) >= icpCandidateRootCap {
			break
		}
	}
	if len(candidates) == 0 {
		warn.add("未定位到公司官网域名：搜索引擎没有返回可用结果。请直接输入域名或 ICP 备案号。")
		return
	}

	type rootInfo struct {
		root   string
		record *icpRecord
		order  int
	}
	infos := make([]rootInfo, 0, len(candidates))
	rateLimited := false
	for i, root := range candidates {
		info := rootInfo{root: root, order: i}
		rec, lookupErr := s.lookupICP(ctx, client, root)
		if lookupErr != nil {
			var rl *icpRateLimitError
			if errors.As(lookupErr, &rl) {
				warn.add("ICP 备案数据源当前限频，本次仅展示搜索引擎与 DNS 结果；可在「数据源」中填入自有 ID/Key 提升额度。")
				rateLimited = true
			} else {
				warn.add("备案查询失败: " + lookupErr.Error())
			}
		} else if rec != nil {
			info.record = rec
			res.Records = appendUniqueICPRecord(res.Records, *rec)
			if res.Company == query && rec.Unit != "" && companyNameMatch(query, rec.Unit) {
				res.Company = rec.Unit
			}
		}
		infos = append(infos, info)
		if rateLimited {
			// 数据源已限频，后续候选域名不再重复打接口。
			for _, rest := range candidates[i+1:] {
				infos = append(infos, rootInfo{root: rest, order: len(infos)})
			}
			break
		}
	}

	sort.SliceStable(infos, func(i, j int) bool {
		if (infos[i].record != nil) != (infos[j].record != nil) {
			return infos[i].record != nil
		}
		return infos[i].order < infos[j].order
	})

	// 搜索候选里可能混入同名关键词带出的无关站点。保留：本地企业范围、有备案记录、
	// 或搜索结果标题包含企业核心词的域名；全部被过滤时至少保留第一个候选。
	core := companyCoreName(query)
	filtered := make([]rootInfo, 0, len(infos))
	for _, info := range infos {
		keep := localSet[info.root] || info.record != nil
		if !keep && core != "" {
			for _, title := range hitTitles[info.root] {
				if strings.Contains(companyCoreName(title), core) {
					keep = true
					break
				}
			}
		}
		if keep {
			filtered = append(filtered, info)
		}
	}
	if len(filtered) == 0 && len(infos) > 0 {
		filtered = infos[:1]
	}
	infos = filtered

	// 同名不同主体：备案主体与本次选定企业不一致的根域保留在结果里供人判断，
	// 但不参与自动入库，避免把另一家公司的域名/IP 挂到当前企业名下。
	if res.Company != "" && res.Company != query {
		var excluded []string
		for _, info := range infos {
			if localSet[info.root] || info.record == nil || info.record.Unit == "" {
				continue
			}
			if companyNameMatch(res.Company, info.record.Unit) {
				continue
			}
			if res.syncExcludeRoots == nil {
				res.syncExcludeRoots = map[string]bool{}
			}
			res.syncExcludeRoots[info.root] = true
			excluded = append(excluded, info.root)
		}
		if len(excluded) > 0 {
			warn.add("以下域名的备案主体与「" + res.Company + "」不一致，已保留但不会自动入库：" + strings.Join(excluded, "、"))
		}
	}

	expanded := 0
	for _, info := range infos {
		acc.add(info.root, "搜索引擎", nil, true)
		if expanded < icpExpandRootCap {
			expanded++
			s.gatherRootDomains(ctx, client, info.root, acc, warn)
		}
	}
}

func (s *Server) runICPCodeMode(
	ctx context.Context, client *http.Client, res *icpQueryResult, warn *icpWarningList,
	acc *icpHostSet, query string,
) {
	normalized := db.NormalizeICP(query)
	if normalized == "" {
		warn.add("备案号为空。")
		return
	}
	rows, err := s.assetStore().ICPAssetRows(normalized, 600)
	if err != nil {
		warn.add("本地资产查询失败: " + err.Error())
		return
	}
	if len(rows) == 0 {
		warn.add("本地资产库没有匹配该备案号的记录；离线备案库不支持按备案号反查，请改用公司名称或域名查询。")
		return
	}
	companyNames := make([]string, 0, 3)
	roots := make([]string, 0, 8)
	seenRoot := map[string]bool{}
	seenName := map[string]bool{}
	for _, row := range rows {
		if row.CompanyName != "" && !seenName[row.CompanyName] {
			seenName[row.CompanyName] = true
			companyNames = append(companyNames, row.CompanyName)
		}
		host := normalizeICPInputHost(row.Domain)
		if host == "" {
			if ip := strings.TrimSpace(row.IP); net.ParseIP(ip) != nil {
				acc.addIPOnly(ip, "本地资产")
			}
			continue
		}
		if isForbiddenHost(host) {
			continue
		}
		root := row.RootDomain
		if root == "" {
			root, _ = db.RootDomain(host)
		}
		if root == "" {
			root = host
		}
		ips := []string{}
		if ip := strings.TrimSpace(row.IP); net.ParseIP(ip) != nil {
			ips = append(ips, ip)
		}
		acc.add(host, "本地资产", ips, true)
		if !seenRoot[root] {
			seenRoot[root] = true
			roots = append(roots, root)
		}
	}
	sort.Strings(companyNames)
	if len(companyNames) > 0 {
		res.Company = companyNames[0]
	}
	recordUnit := strings.Join(companyNames, " / ")
	if recordUnit == "" {
		recordUnit = "备案号 " + normalized
	}
	res.Records = append(res.Records, icpRecord{
		Unit: recordUnit, ICP: query, Source: "本地资产库",
		Domain: strings.Join(roots, ", "),
	})

	// 只对前两个根域做被动扩展，避免一次备案号查询把结果撑爆。
	if len(roots) > 2 {
		roots = roots[:2]
	}
	for _, root := range roots {
		s.gatherRootDomains(ctx, client, root, acc, warn)
	}
}

// gatherRootDomains 汇总一个根域下已知/可发现的域名：本地资产、被动 DNS、
// hackertarget 的 host,ip 列表。DNS 解析在 finalize 阶段统一做。
func (s *Server) gatherRootDomains(
	ctx context.Context, client *http.Client, root string, acc *icpHostSet, warn *icpWarningList,
) {
	if root == "" || isForbiddenHost(root) {
		return
	}
	addCap := func(n int) bool { return acc.countForRoot(root) >= n }

	if rows, err := s.assetStore().LocalDomainsByRoot(root, icpMaxPerRoot); err == nil {
		for _, row := range rows {
			host := normalizeICPInputHost(row.Domain)
			if host == "" || isForbiddenHost(host) {
				continue
			}
			var ips []string
			if ip := strings.TrimSpace(row.IP); net.ParseIP(ip) != nil {
				ips = []string{ip}
			}
			acc.add(host, "本地资产", ips, host == root)
			if addCap(icpMaxPerRoot) {
				break
			}
		}
	}

	names, sdWarn := passiveSubdomains(ctx, client, root, icpMaxPerRoot)
	if sdWarn != "" {
		warn.add(sdWarn)
	}
	for _, name := range names {
		if addCap(icpMaxPerRoot) {
			break
		}
		acc.add(name, "被动 DNS", nil, false)
	}

	hostIPs, htWarn := hostSearchRecords(ctx, client, root, icpMaxPerRoot)
	if htWarn != "" {
		warn.add(htWarn)
	}
	for host, ips := range hostIPs {
		if addCap(icpMaxPerRoot) {
			break
		}
		acc.add(host, "被动 DNS", ips, false)
	}
}

// finalizeICPDomains 解析仍缺 IP 的主机名，过滤出已解析域名并标记入库状态。
func (s *Server) finalizeICPDomains(
	ctx context.Context, res *icpQueryResult, acc *icpHostSet, existing map[string]bool,
) {
	all := acc.orderedHosts(acc.rootOrder, icpMaxDomains)
	needResolve := make([]string, 0, len(all))
	for _, host := range all {
		if len(acc.ips[host]) == 0 {
			needResolve = append(needResolve, host)
		}
		if len(needResolve) >= icpResolveCap {
			break
		}
	}
	if len(needResolve) > 0 {
		for host, ips := range resolveICPHosts(ctx, needResolve, icpResolveCap) {
			acc.add(host, "DNS 解析", ips, false)
		}
	}

	ipSeen := map[string]bool{}
	hosts := make([]string, 0, icpMaxDomains)
	for _, host := range acc.orderedHosts(acc.rootOrder, icpMaxDomains) {
		ips := acc.ips[host]
		if len(ips) == 0 && !acc.must[host] {
			continue
		}
		hosts = append(hosts, host)
		if len(hosts) >= icpMaxDomains {
			break
		}
	}
	if len(existing) == 0 && len(hosts) > 0 {
		if found, err := s.assetStore().ExistingDomains(hosts); err == nil {
			existing = found
		}
	}
	for _, host := range hosts {
		ips := acc.ips[host]
		if ips == nil {
			ips = []string{}
		}
		root, _ := db.RootDomain(host)
		if root == "" {
			root = host
		}
		sources := make([]string, 0, len(acc.sources[host]))
		for source := range acc.sources[host] {
			sources = append(sources, source)
		}
		sort.Strings(sources)
		res.Domains = append(res.Domains, icpDomain{
			Domain: host, IPs: ips, Sources: sources, Existing: existing[host], Root: root,
		})
		for _, ip := range ips {
			ipSeen[ip] = true
		}
	}
	res.IPCount = len(ipSeen)
}

// =====================================================================
// 第三方查询
// =====================================================================

func (s *Server) lookupICP(ctx context.Context, client *http.Client, root string) (*icpRecord, error) {
	if rec, err, ok := icpCacheGet(root); ok {
		return rec, err
	}
	id, key := s.icpAPICredentials()
	q := url.Values{}
	q.Set("id", id)
	q.Set("key", key)
	q.Set("domain", root)
	body, status, err := fetchICPTText(ctx, client, icpAPIEndpoint+"?"+q.Encode(), 1<<20)
	if err != nil {
		return nil, fmt.Errorf("ICP 数据源请求失败: %w", err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("ICP 数据源返回 HTTP %d", status)
	}
	var resp apihzICPResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("ICP 数据源响应解析失败: %w", err)
	}
	if resp.Code == 200 && strings.TrimSpace(resp.Unit) != "" {
		rec := &icpRecord{
			Unit:      strings.TrimSpace(resp.Unit),
			ICP:       strings.TrimSpace(resp.ICP),
			Nature:    strings.TrimSpace(resp.Type),
			Domain:    firstNonEmpty(strings.TrimSpace(resp.Domain), root),
			AuditTime: strings.TrimSpace(resp.Time),
			Source:    "apihz.cn",
		}
		icpCachePut(root, rec)
		return rec, nil
	}
	msg := strings.TrimSpace(resp.Msg)
	if strings.Contains(msg, "频次") {
		limitErr := &icpRateLimitError{msg: "ICP 数据源限频: " + msg}
		icpCachePutRateLimit(root, limitErr.msg)
		return nil, limitErr
	}
	if resp.Code == 200 || strings.Contains(msg, "未查询") || strings.Contains(msg, "不存在") ||
		strings.Contains(msg, "没有") || strings.Contains(msg, "无记录") {
		icpCachePutNegative(root)
		return nil, nil
	}
	return nil, fmt.Errorf("ICP 数据源返回: %s", firstNonEmpty(msg, fmt.Sprintf("code=%d", resp.Code)))
}

func (s *Server) searchWeb(ctx context.Context, client *http.Client, query string) ([]icpSearchHit, string) {
	key := "q:" + strings.ToLower(strings.TrimSpace(query))
	if hits, ok := icpSearchCacheGet(key); ok {
		return hits, ""
	}
	hits, ddgErr := searchDuckDuckGo(ctx, client, query)
	if len(hits) == 0 {
		base := strings.TrimSuffix(query, " 官网")
		if base != "" && base != query {
			hits, ddgErr = searchDuckDuckGo(ctx, client, base)
		}
	}
	if len(hits) == 0 {
		hits, ddgErr = searchBing(ctx, client, query)
	}
	if len(hits) == 0 {
		if ddgErr != nil {
			return nil, "搜索引擎不可用: " + ddgErr.Error()
		}
		return nil, "搜索引擎没有返回可用结果。"
	}
	icpSearchCachePut(key, hits)
	return hits, ""
}

func searchDuckDuckGo(ctx context.Context, client *http.Client, query string) ([]icpSearchHit, error) {
	q := url.Values{}
	q.Set("q", query)
	body, status, err := fetchICPTText(ctx, client, "https://html.duckduckgo.com/html/?"+q.Encode(), 4<<20)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("DuckDuckGo HTTP %d", status)
	}
	return parseDuckDuckGoHits(body, icpSearchHitCap), nil
}

func searchBing(ctx context.Context, client *http.Client, query string) ([]icpSearchHit, error) {
	q := url.Values{}
	q.Set("q", query)
	q.Set("setlang", "zh-CN")
	body, status, err := fetchICPTText(ctx, client, "https://cn.bing.com/search?"+q.Encode(), 6<<20)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("Bing HTTP %d", status)
	}
	return parseBingHits(body, icpSearchHitCap), nil
}

func passiveSubdomains(
	ctx context.Context, client *http.Client, root string, limit int,
) ([]string, string) {
	q := url.Values{}
	q.Set("domain", root)
	body, status, err := fetchICPTText(ctx, client, "https://api.subdomain.center/?"+q.Encode(), 8<<20)
	if err != nil {
		return nil, "被动 DNS（subdomain.center）请求失败: " + err.Error()
	}
	if status != http.StatusOK {
		return nil, fmt.Sprintf("被动 DNS（subdomain.center）返回 HTTP %d", status)
	}
	var arr []string
	if err := json.Unmarshal(body, &arr); err != nil {
		return nil, "被动 DNS（subdomain.center）响应解析失败: " + err.Error()
	}
	out := make([]string, 0, len(arr))
	seen := map[string]bool{}
	for _, raw := range arr {
		host := normalizeICPInputHost(raw)
		if host == "" || seen[host] || isForbiddenHost(host) {
			continue
		}
		if host != root && !strings.HasSuffix(host, "."+root) {
			continue
		}
		seen[host] = true
		out = append(out, host)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) < len(out[j])
		}
		return out[i] < out[j]
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, ""
}

func hostSearchRecords(
	ctx context.Context, client *http.Client, root string, limit int,
) (map[string][]string, string) {
	q := url.Values{}
	q.Set("q", root)
	body, status, err := fetchICPTText(ctx, client, "https://api.hackertarget.com/hostsearch/?"+q.Encode(), 4<<20)
	if err != nil {
		return nil, "被动 DNS（hackertarget）请求失败: " + err.Error()
	}
	if status != http.StatusOK {
		return nil, fmt.Sprintf("被动 DNS（hackertarget）返回 HTTP %d", status)
	}
	text := strings.TrimSpace(string(body))
	firstLine := strings.ToLower(strings.TrimSpace(strings.SplitN(text, "\n", 2)[0]))
	if strings.Contains(firstLine, "api count exceeded") || strings.Contains(firstLine, "error") ||
		strings.Contains(firstLine, "no records") {
		return nil, "被动 DNS（hackertarget）额度用尽或未返回记录。"
	}
	out := map[string][]string{}
	names := make([]string, 0)
	count := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ",", 2)
		if len(parts) != 2 {
			continue
		}
		host := normalizeICPInputHost(parts[0])
		ip := strings.TrimSpace(parts[1])
		if host == "" || isForbiddenHost(host) || net.ParseIP(ip) == nil {
			continue
		}
		if host != root && !strings.HasSuffix(host, "."+root) {
			continue
		}
		if _, ok := out[host]; !ok {
			names = append(names, host)
		}
		out[host] = appendUniqueString(out[host], ip)
		count++
		if count >= limit {
			break
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if len(names[i]) != len(names[j]) {
			return len(names[i]) < len(names[j])
		}
		return names[i] < names[j]
	})
	ordered := make(map[string][]string, len(out))
	for _, name := range names {
		ordered[name] = out[name]
	}
	return ordered, ""
}

// =====================================================================
// HTML 解析（DuckDuckGo / Bing）
// =====================================================================

func parseDuckDuckGoHits(body []byte, limit int) []icpSearchHit {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	out := make([]icpSearchHit, 0, limit)
	seen := map[string]bool{}
	walkHTML(doc, func(n *html.Node) {
		if len(out) >= limit || n.Type != html.ElementNode || n.Data != "a" || !hasHTMLClass(n, "result__a") {
			return
		}
		href := htmlAttr(n, "href")
		target := duckDuckGoTarget(href)
		domain := searchDomain(target)
		if domain == "" || seen[domain] || isForbiddenHost(domain) || deniedSearchDomain(domain) {
			return
		}
		seen[domain] = true
		out = append(out, icpSearchHit{URL: target, Title: nodeText(n), Domain: domain})
	})
	return out
}

func duckDuckGoTarget(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	if target := u.Query().Get("uddg"); target != "" {
		if decoded, err := url.QueryUnescape(target); err == nil {
			return decoded
		}
		return target
	}
	return href
}

func parseBingHits(body []byte, limit int) []icpSearchHit {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	out := make([]icpSearchHit, 0, limit)
	seen := map[string]bool{}
	walkHTML(doc, func(n *html.Node) {
		if len(out) >= limit || n.Type != html.ElementNode || n.Data != "li" || !hasHTMLClass(n, "b_algo") {
			return
		}
		anchor := firstHTMLDescendant(n, func(x *html.Node) bool {
			if x.Type != html.ElementNode || x.Data != "h2" {
				return false
			}
			link := firstHTMLDescendant(x, func(y *html.Node) bool {
				return y.Type == html.ElementNode && y.Data == "a" && htmlAttr(y, "href") != ""
			})
			return link != nil
		})
		if anchor == nil {
			return
		}
		anchor = firstHTMLDescendant(anchor, func(x *html.Node) bool {
			return x.Type == html.ElementNode && x.Data == "a" && htmlAttr(x, "href") != ""
		})
		if anchor == nil {
			return
		}
		target := htmlAttr(anchor, "href")
		domain := searchDomain(target)
		if domain == "" || seen[domain] || isForbiddenHost(domain) || deniedSearchDomain(domain) {
			return
		}
		seen[domain] = true
		out = append(out, icpSearchHit{URL: target, Title: nodeText(anchor), Domain: domain})
	})
	if len(out) == 0 {
		// Bing 偶尔改版：没有 b_algo 时退回所有 h2 内链接。
		walkHTML(doc, func(n *html.Node) {
			if len(out) >= limit || n.Type != html.ElementNode || n.Data != "h2" {
				return
			}
			anchor := firstHTMLDescendant(n, func(x *html.Node) bool {
				return x.Type == html.ElementNode && x.Data == "a" && htmlAttr(x, "href") != ""
			})
			if anchor == nil {
				return
			}
			target := htmlAttr(anchor, "href")
			domain := searchDomain(target)
			if domain == "" || seen[domain] || isForbiddenHost(domain) || deniedSearchDomain(domain) {
				return
			}
			seen[domain] = true
			out = append(out, icpSearchHit{URL: target, Title: nodeText(anchor), Domain: domain})
		})
	}
	return out
}

func walkHTML(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walkHTML(child, fn)
	}
}

func firstHTMLDescendant(n *html.Node, match func(*html.Node) bool) *html.Node {
	if match(n) {
		return n
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if found := firstHTMLDescendant(child, match); found != nil {
			return found
		}
	}
	return nil
}

func htmlAttr(n *html.Node, name string) string {
	for _, attr := range n.Attr {
		if strings.EqualFold(attr.Key, name) {
			return attr.Val
		}
	}
	return ""
}

func hasHTMLClass(n *html.Node, class string) bool {
	for _, field := range strings.Fields(htmlAttr(n, "class")) {
		if field == class {
			return true
		}
	}
	return false
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	walkHTML(n, func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
		}
	})
	return strings.TrimSpace(b.String())
}

func searchDomain(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		// cite 文本常是裸域名。
		u, err = url.Parse("http://" + raw)
		if err != nil || u.Hostname() == "" {
			return ""
		}
	}
	host := normalizeICPInputHost(u.Hostname())
	if host == "" {
		return ""
	}
	root, _ := db.RootDomain(host)
	return root
}

// =====================================================================
// DNS 解析
// =====================================================================

func resolveICPHosts(ctx context.Context, hosts []string, limit int) map[string][]string {
	out := map[string][]string{}
	if len(hosts) == 0 {
		return out
	}
	if limit > 0 && len(hosts) > limit {
		hosts = hosts[:limit]
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, icpResolveParallel)
	for _, host := range hosts {
		host := host
		if host == "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			resolveCtx, cancel := context.WithTimeout(ctx, icpResolveTimeout)
			defer cancel()
			ips, err := net.DefaultResolver.LookupHost(resolveCtx, host)
			if err != nil || len(ips) == 0 {
				return
			}
			clean := make([]string, 0, len(ips))
			for _, ip := range ips {
				if net.ParseIP(ip) != nil {
					clean = append(clean, ip)
				}
			}
			if len(clean) == 0 {
				return
			}
			mu.Lock()
			out[host] = clean
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// =====================================================================
// 主机集合
// =====================================================================

type icpHostSet struct {
	ips       map[string][]string
	sources   map[string]map[string]bool
	must      map[string]bool
	rootOf    map[string]string
	rootOrder []string
	hosts     map[string]bool
}

func newICPHostSet() *icpHostSet {
	return &icpHostSet{
		ips: map[string][]string{}, sources: map[string]map[string]bool{},
		must: map[string]bool{}, rootOf: map[string]string{}, hosts: map[string]bool{},
	}
}

func (a *icpHostSet) add(host, source string, ips []string, must bool) {
	host = normalizeICPInputHost(host)
	if host == "" || isForbiddenHost(host) {
		return
	}
	a.hosts[host] = true
	if must {
		a.must[host] = true
	}
	root, _ := db.RootDomain(host)
	if root == "" {
		root = host
	}
	if a.rootOf[host] == "" {
		a.rootOf[host] = root
	}
	if _, ok := a.rootOf[root]; !ok && host == root {
		a.rootOf[root] = root
	}
	if source != "" {
		if a.sources[host] == nil {
			a.sources[host] = map[string]bool{}
		}
		a.sources[host][source] = true
	}
	for _, ip := range normalizeIPList(ips) {
		a.ips[host] = appendUniqueString(a.ips[host], ip)
	}
	if host == root {
		found := false
		for _, existing := range a.rootOrder {
			if existing == root {
				found = true
				break
			}
		}
		if !found {
			a.rootOrder = append(a.rootOrder, root)
		}
	}
}

func (a *icpHostSet) addIPOnly(ip, source string) {
	if net.ParseIP(ip) == nil {
		return
	}
	// IP-only rows have no domain; store under the IP as an informational host is
	// useless for asset sync, so they are intentionally ignored here.
	_ = source
}

func (a *icpHostSet) countForRoot(root string) int {
	count := 0
	for host := range a.hosts {
		if host == root || strings.HasSuffix(host, "."+root) {
			count++
		}
	}
	return count
}

func (a *icpHostSet) orderedHosts(rootOrder []string, limit int) []string {
	out := make([]string, 0, len(a.hosts))
	for host := range a.hosts {
		out = append(out, host)
	}
	rootRank := map[string]int{}
	for i, root := range rootOrder {
		rootRank[root] = i
	}
	sort.Slice(out, func(i, j int) bool {
		ri, iIsRoot := rootRank[out[i]]
		rj, jIsRoot := rootRank[out[j]]
		if iIsRoot != jIsRoot {
			return iIsRoot
		}
		if iIsRoot && ri != rj {
			return ri < rj
		}
		if len(out[i]) != len(out[j]) {
			return len(out[i]) < len(out[j])
		}
		return out[i] < out[j]
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// =====================================================================
// 工具
// =====================================================================

type icpWarningList struct {
	res  *icpQueryResult
	seen map[string]bool
}

func (w *icpWarningList) add(msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	if w.seen[msg] {
		return
	}
	w.seen[msg] = true
	w.res.Warnings = append(w.res.Warnings, msg)
}

func fetchICPTText(
	ctx context.Context, client *http.Client, rawURL string, maxBytes int64,
) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", icpUserAgent)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.6")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

var icpForbiddenSuffixes = []string{
	".gov.cn", ".gov", ".mil.cn", ".gov.hk", ".gov.mo", ".gov.tw",
}

// isForbiddenHost 执行操作者设定的唯一硬禁区：政府/军队域名不做任何查询与解析。
func isForbiddenHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	// UTS46 会把表意句号（U+3002）与全角句号（U+FF0E）映射成 "."。不先归一化，
	// “example。gov。cn” 这类输入会绕过后缀判定并触发对外查询。
	if ascii, err := idna.Lookup.ToASCII(h); err == nil && ascii != "" {
		h = strings.ToLower(strings.TrimSuffix(ascii, "."))
	}
	for _, suffix := range icpForbiddenSuffixes {
		if h == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

var icpDeniedSearchDomains = []string{
	"bing.com", "microsoft.com", "msn.com", "live.com", "duckduckgo.com",
	"baidu.com", "zhihu.com", "sogou.com", "so.com", "360.cn",
	"wikipedia.org", "qcc.com", "tianyancha.com", "aiqicha.com",
	"douban.com", "weibo.com", "csdn.net", "cnblogs.com", "jianshu.com",
}

func deniedSearchDomain(domain string) bool {
	domain = strings.ToLower(strings.TrimSpace(domain))
	for _, denied := range icpDeniedSearchDomains {
		if domain == denied || strings.HasSuffix(domain, "."+denied) {
			return true
		}
	}
	return false
}

func normalizeICPInputHost(raw string) string {
	host := hostFromICPInput(raw)
	if host == "" {
		return ""
	}
	host = strings.TrimPrefix(host, "*.")
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		host = ascii
	}
	if !validICPHost(host) {
		return ""
	}
	return host
}

func hostFromICPInput(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "//") {
		s = "http:" + s
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSpace(s)
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	return strings.ToLower(strings.TrimSuffix(s, "."))
}

func validICPHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if net.ParseIP(host) != nil {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return false
			}
		}
	}
	return true
}

func normalizeIPList(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		for _, part := range strings.Split(value, ",") {
			ip := strings.TrimSpace(part)
			if net.ParseIP(ip) != nil {
				out = appendUniqueString(out, ip)
			}
		}
	}
	return out
}

// splitIPFamilies separates A (IPv4) and AAAA (IPv6) record values so each
// subdomain row is stored under the correct DNS record type.
func splitIPFamilies(ips []string) (v4, v6 []string) {
	for _, ip := range ips {
		parsed := net.ParseIP(ip)
		if parsed == nil {
			continue
		}
		if parsed.To4() != nil {
			v4 = append(v4, ip)
		} else {
			v6 = append(v6, ip)
		}
	}
	return v4, v6
}

func appendUniqueString(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func appendUniqueICPRecord(list []icpRecord, rec icpRecord) []icpRecord {
	for _, existing := range list {
		if existing.Unit == rec.Unit && existing.ICP == rec.ICP && existing.Domain == rec.Domain {
			return list
		}
	}
	return append(list, rec)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func icpLookupWarning(err error) string {
	var rl *icpRateLimitError
	if errors.As(err, &rl) {
		return "ICP 备案数据源当前限频，本次未获取备案主体；可在「数据源」中填入自有 ID/Key 提升额度。"
	}
	return "备案查询失败: " + err.Error()
}

var companyCoreReplacer = strings.NewReplacer(
	"（", "", "）", "", "(", "", ")", "", "　", "", " ", "", "\t", "",
	"有限责任公司", "", "股份有限公司", "", "有限公司", "", "分公司", "", "集团", "",
	"科技", "", "网络", "", "信息", "", "技术", "", "计算机", "", "系统", "",
	"股份", "", "实业", "", "控股", "", "发展", "", "文化", "", "传媒", "",
	"北京", "", "上海", "", "深圳", "", "广州", "", "杭州", "", "南京", "",
	"成都", "", "武汉", "", "西安", "", "天津", "", "重庆", "", "苏州", "",
	"广东", "", "浙江", "", "江苏", "", "中国", "",
)

func companyCoreName(name string) string {
	return companyCoreReplacer.Replace(strings.ToLower(strings.TrimSpace(name)))
}

// companyNameMatch 是展示层的宽松匹配：只用于推荐同步用的企业名，不做归属判定。
func companyNameMatch(a, b string) bool {
	ca := companyCoreName(a)
	cb := companyCoreName(b)
	if ca == "" || cb == "" {
		return false
	}
	if ca == cb {
		return true
	}
	if len([]rune(ca)) >= 2 && len([]rune(cb)) >= 2 {
		if strings.Contains(ca, cb) || strings.Contains(cb, ca) {
			return true
		}
	}
	return false
}
