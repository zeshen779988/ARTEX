// cve_warm.go keeps the local NVD mirror useful. lookup_cve is only as good as
// the local rows: a cold mirror turns every query into a rate-limited online
// fetch (6.5s/request). This warms a curated list of high-frequency products in
// the background at startup and refreshes it daily. Failures (offline, NVD
// throttling) are logged at most once per product and never block anything.
//
// Disable with ARTEX_CVE_WARM=off.
package server

import (
	"context"
	"database/sql"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
)

// cveWarmProducts is the bootstrap set: components that show up on enterprise
// web engagements and whose version→CVE mapping the planner actually uses.
var cveWarmProducts = []string{
	"apache:log4j", "vmware:spring_framework", "vmware:spring_boot",
	"f5:nginx", "apache:http_server", "apache:tomcat",
	"oracle:weblogic_server", "alibaba:fastjson", "apache:shiro",
	"thinkphp:thinkphp", "apache:struts", "jenkins:jenkins",
	"gitlab:gitlab", "atlassian:confluence", "atlassian:jira",
	"redis:redis", "oracle:mysql", "postgresql:postgresql",
	"openbsd:openssh", "microsoft:exchange_server", "citrix:netscaler",
	"fortinet:fortios", "f5:big-ip", "vmware:vcenter_server",
	"zabbix:zabbix", "grafana:grafana", "elastic:elasticsearch",
	"kubernetes:kubernetes", "docker:docker", "wordpress:wordpress",
}

func (s *Server) startCVEWarm() {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("ARTEX_CVE_WARM")), "off") {
		log.Printf("[cve-warm] disabled by ARTEX_CVE_WARM=off")
		return
	}
	go func() {
		// Let startup settle before the first network call.
		select {
		case <-time.After(45 * time.Second):
		case <-s.ctx.Done():
			return
		}
		for {
			s.warmCVEPass()
			select {
			case <-time.After(24 * time.Hour):
			case <-s.ctx.Done():
				return
			}
		}
	}()
}

// warmCVEPass fills products that have no local rows yet. Existing products are
// left alone on the initial pass; the daily refresh re-upserts them with fresh
// NVD data.
func (s *Server) warmCVEPass() {
	filled, skipped, failed := 0, 0, 0
	// Compute staleness ONCE: our own upserts refresh max(updated_at), so checking
	// per product would make every later product look fresh during the same pass.
	refresh := s.cveRefreshDue()
	for _, product := range cveWarmProducts {
		select {
		case <-s.ctx.Done():
			return
		default:
		}
		// product is "vendor:name"; CPE lookups use the product name part.
		name := product
		if i := strings.LastIndex(product, ":"); i >= 0 {
			name = product[i+1:]
		}
		_, total, err := s.m.pg.SearchCVEs(db.CVEFilter{Product: name, Limit: 1})
		if err == nil && total > 0 && !refresh {
			skipped++
			continue
		}
		ctx, cancel := context.WithTimeout(s.ctx, 40*time.Second)
		got := s.collectNVD(ctx, url.Values{"virtualMatchString": {padCPE("cpe:2.3:a:" + product)}}, 50)
		cancel()
		if len(got) == 0 {
			failed++
			continue
		}
		if err := s.m.pg.UpsertCVEs(got); err != nil {
			log.Printf("[cve-warm] 写入 %s 失败: %v", product, err)
			failed++
			continue
		}
		filled++
		log.Printf("[cve-warm] %s: 本地新增/更新 %d 条", product, len(got))
	}
	log.Printf("[cve-warm] 完成: 更新 %d 个产品, 已有跳过 %d, 无结果/失败 %d (本地共 %d 条)", filled, skipped, failed, s.cveTotal())
}

// cveRefreshDue reports whether the mirror is old enough to re-fetch existing
// products. We approximate "last refresh" with the newest updated_at row.
func (s *Server) cveRefreshDue() bool {
	var newest sql.NullTime
	if err := s.m.pg.QueryRow(`SELECT max(updated_at) FROM cve_entries`).Scan(&newest); err != nil || !newest.Valid {
		return true
	}
	return time.Since(newest.Time) > 7*24*time.Hour
}

func (s *Server) cveTotal() int {
	n, _ := s.m.pg.CVECount()
	return n
}