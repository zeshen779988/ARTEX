package server

import (
	"net/http"
	"testing"
)

func TestClassifyICPQuery(t *testing.T) {
	cases := []struct {
		query string
		want  string
	}{
		{"tencent.com", "domain"},
		{"https://www.tencent.com/about", "domain"},
		{"腾讯科技（深圳）有限公司", "company"},
		{"粤ICP备05085222号-1", "icp"},
		{"京ICP备12345678号", "icp"},
		{"1.2.3.4", "ip"},
		{"2001:db8::1", "ip"},
	}
	for _, tc := range cases {
		if got := classifyICPQuery(tc.query); got != tc.want {
			t.Errorf("classifyICPQuery(%q) = %q, want %q", tc.query, got, tc.want)
		}
	}
}

func TestIsForbiddenHost(t *testing.T) {
	forbidden := []string{
		"beian.miit.gov.cn", "www.xxx.gov.cn", "example.gov", "foo.mil.cn",
		"foo.gov.hk", "foo.gov.mo", "foo.gov.tw", "gov.cn",
		"example。gov。cn", "example．gov．cn", "example.gov.cn。", "EXAMPLE.GOV.CN.",
	}
	for _, host := range forbidden {
		if !isForbiddenHost(host) {
			t.Errorf("isForbiddenHost(%q) = false, want true", host)
		}
	}
	allowed := []string{"tencent.com", "gov.example.com", "mygov.cn", "example.com"}
	for _, host := range allowed {
		if isForbiddenHost(host) {
			t.Errorf("isForbiddenHost(%q) = true, want false", host)
		}
	}
}

func TestNormalizeICPInputHost(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://www.Example.com/path?q=1", "www.example.com"},
		{"www.example.com:8443", "www.example.com"},
		{"*.api.example.com", "api.example.com"},
		{"example.com.", "example.com"},
		{"example。com", "example.com"},
		{"user@example.com", "example.com"},
		{"1.2.3.4", ""},
		{"localhost", ""},
	}
	for _, tc := range cases {
		if got := normalizeICPInputHost(tc.raw); got != tc.want {
			t.Errorf("normalizeICPInputHost(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestParseDuckDuckGoHits(t *testing.T) {
	body := []byte(`<html><body>
<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fwww.tencent.com%2F&rut=x">Home - Tencent</a>
<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fbeian.miit.gov.cn%2F">gov</a>
<a class="result__a" href="https://www.tencent.com/about">duplicate</a>
<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fcareers.tencent.com%2Fhome">careers</a>
</body></html>`)
	hits := parseDuckDuckGoHits(body, 8)
	if len(hits) != 1 {
		t.Fatalf("got %d hits, want 1 (careers.tencent.com collapses to tencent.com): %+v", len(hits), hits)
	}
	if hits[0].Domain != "tencent.com" {
		t.Fatalf("unexpected domains: %+v", hits)
	}
}

func TestParseBingHits(t *testing.T) {
	body := []byte(`<html><body>
<li class="b_algo"><h2><a href="https://www.tencent.com/">Home - Tencent</a></h2></li>
<li class="b_algo"><h2><a href="https://baike.baidu.com/item/x">baike</a></h2></li>
<li class="b_algo"><h2><a href="https://example.gov/index">gov</a></h2></li>
</body></html>`)
	hits := parseBingHits(body, 8)
	if len(hits) != 1 || hits[0].Domain != "tencent.com" {
		t.Fatalf("unexpected hits: %+v", hits)
	}
}

func TestParseBingHitsFallback(t *testing.T) {
	body := []byte(`<html><body><h2><a href="https://www.example.org/">Example</a></h2></body></html>`)
	hits := parseBingHits(body, 8)
	if len(hits) != 1 || hits[0].Domain != "example.org" {
		t.Fatalf("unexpected hits: %+v", hits)
	}
}

func TestCompanyNameMatch(t *testing.T) {
	if !companyNameMatch("腾讯科技（深圳）有限公司", "深圳市腾讯计算机系统有限公司") {
		t.Error("expected Tencent variants to match")
	}
	if companyNameMatch("北京百度网讯科技有限公司", "阿里巴巴（中国）有限公司") {
		t.Error("expected unrelated companies not to match")
	}
}

func TestICPHostSetSkipsForbidden(t *testing.T) {
	acc := newICPHostSet()
	acc.add("www.tencent.com", "被动 DNS", []string{"1.2.3.4"}, false)
	acc.add("beian.miit.gov.cn", "被动 DNS", []string{"5.6.7.8"}, true)
	hosts := acc.orderedHosts(nil, 100)
	if len(hosts) != 1 || hosts[0] != "www.tencent.com" {
		t.Fatalf("unexpected hosts: %+v", hosts)
	}
}

func TestAutoSyncTarget(t *testing.T) {
	domainMode := &icpQueryResult{
		Query: "tencent.com", Mode: "domain", Company: "",
		Records: []icpRecord{{ICP: "粤B2-20090059-1"}},
		Domains: []icpDomain{
			{Domain: "tencent.com", Root: "tencent.com", IPs: []string{"1.2.3.4"}},
			{Domain: "www.tencent.com", Root: "tencent.com"},
		},
	}
	company, icp, domains := autoSyncTarget(domainMode)
	if company != "tencent.com" || icp != "粤B2-20090059-1" || len(domains) != 2 {
		t.Fatalf("domain mode target = %q/%q/%d", company, icp, len(domains))
	}
	if domains[1].Domain != "www.tencent.com" {
		t.Fatalf("unexpected domain payload: %+v", domains)
	}

	companyMode := &icpQueryResult{
		Query: "腾讯科技", Mode: "company", Company: "深圳市腾讯计算机系统有限公司",
		Domains: []icpDomain{{Domain: "tencent.com", Root: "tencent.com"}},
	}
	company, icp, domains = autoSyncTarget(companyMode)
	if company != "深圳市腾讯计算机系统有限公司" || icp != "" || len(domains) != 1 {
		t.Fatalf("company mode target = %q/%q/%d", company, icp, len(domains))
	}

	icpMode := &icpQueryResult{
		Query: "粤ICP备05085222号", Mode: "icp", Company: "某公司",
		Domains: []icpDomain{{Domain: "example.com", Root: "example.com"}},
	}
	_, icp, _ = autoSyncTarget(icpMode)
	if icp != "粤ICP备05085222号" {
		t.Fatalf("icp mode icp = %q", icp)
	}

	if company, icp, domains := autoSyncTarget(&icpQueryResult{Query: "empty", Mode: "company"}); company != "" ||
		icp != "" || domains != nil {
		t.Fatalf("empty result should not sync: %q/%q/%v", company, icp, domains)
	}

	excluded := &icpQueryResult{
		Query: "华兴建设", Mode: "company", Company: "华兴建设（上海）有限公司",
		Domains: []icpDomain{
			{Domain: "huaxing-a.com", Root: "huaxing-a.com"},
			{Domain: "huaxing-b.com", Root: "huaxing-b.com"},
		},
		syncExcludeRoots: map[string]bool{"huaxing-b.com": true},
	}
	_, _, domains = autoSyncTarget(excluded)
	if len(domains) != 1 || domains[0].Domain != "huaxing-a.com" {
		t.Fatalf("syncExcludeRoots should drop huaxing-b.com: %+v", domains)
	}
}

func TestICPCheckRedirect(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8080/x",
		"http://10.0.0.5/x",
		"http://169.254.169.254/latest/meta-data",
		"http://localhost/x",
		"https://beian.miit.gov.cn/",
		"https://example。gov。cn/",
	}
	for _, raw := range blocked {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("NewRequest(%q): %v", raw, err)
		}
		if err := icpCheckRedirect(req, nil); err == nil {
			t.Errorf("icpCheckRedirect(%q) = nil, want blocked", raw)
		}
	}
	allowed, err := http.NewRequest(http.MethodGet, "https://www.tencent.com/about", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := icpCheckRedirect(allowed, nil); err != nil {
		t.Fatalf("public redirect should be allowed: %v", err)
	}
	if err := icpCheckRedirect(allowed, make([]*http.Request, 5)); err == nil {
		t.Fatal("redirect chain over 5 hops should be blocked")
	}
}
