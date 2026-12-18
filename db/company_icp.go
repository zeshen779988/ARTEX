package db

import (
	"strings"
)

// ICPAssetRow is one domain-bearing asset row returned by ICPAssetRows, plus the
// matched company name when the asset (or a scope rule) ties it to a company.
type ICPAssetRow struct {
	Type        string
	Domain      string
	RootDomain  string
	IP          string
	CompanyName string
}

// ExistingDomains reports which hostnames already exist as root_domain/subdomain
// assets. It is used by the ICP query page to mark rows that are already in the
// asset inventory before the operator decides what to sync.
func (s *AssetStore) ExistingDomains(hosts []string) (map[string]bool, error) {
	out := make(map[string]bool, len(hosts))
	cleaned := make([]string, 0, len(hosts))
	seen := make(map[string]bool, len(hosts))
	for _, host := range hosts {
		h := strings.ToLower(strings.TrimSpace(host))
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		cleaned = append(cleaned, h)
	}
	if len(cleaned) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
SELECT DISTINCT lower(domain)
FROM assets
WHERE type IN ('root_domain','subdomain')
  AND lower(domain) = ANY($1::text[])`, marshalStringArray(cleaned))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var domain string
		if err := rows.Scan(&domain); err != nil {
			return nil, err
		}
		out[domain] = true
	}
	return out, rows.Err()
}

// LocalDomainRow is one domain already present in the asset inventory for a root
// domain, with its first resolved IP (empty when the row has no A/AAAA value).
type LocalDomainRow struct {
	Domain string
	IP     string
}

// LocalDomainsByRoot returns root_domain/subdomain assets under one registrable
// domain. The ICP query page uses it to surface domains ARTEX already learned
// before reaching out to passive sources.
func (s *AssetStore) LocalDomainsByRoot(root string, limit int) ([]LocalDomainRow, error) {
	root = strings.ToLower(strings.TrimSpace(root))
	if root == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.db.Query(`
SELECT domain, COALESCE(ip, '')
FROM assets
WHERE type IN ('root_domain','subdomain')
  AND root_domain = $1
  AND COALESCE(domain, '') <> ''
ORDER BY domain
LIMIT $2`, root, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LocalDomainRow, 0)
	for rows.Next() {
		var r LocalDomainRow
		if err := rows.Scan(&r.Domain, &r.IP); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ICPAssetRows returns the local assets and company scope domains tied to an ICP
// filing code. Three sources are merged:
//   - assets whose icp/app_icp column equals the normalized code;
//   - assets owned by a company whose scope contains that ICP rule;
//   - domain scope rules of those companies.
//
// The caller normalizes the code with NormalizeICP, matching the attribution
// logic in companies.go.
func (s *AssetStore) ICPAssetRows(normalizedICP string, limit int) ([]ICPAssetRow, error) {
	if normalizedICP == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.db.Query(`
WITH matched_companies AS (
    SELECT DISTINCT c.id AS company_id, c.name
    FROM companies c
    JOIN company_scope cs ON cs.company_id = c.id
    WHERE cs.kind = 'icp' AND cs.value = $1
),
matched AS (
    SELECT a.type,
           COALESCE(a.domain, '') AS domain,
           COALESCE(a.root_domain, '') AS root_domain,
           COALESCE(a.ip, '') AS ip,
           COALESCE(mc.name, '') AS company_name
    FROM assets a
    LEFT JOIN matched_companies mc ON mc.company_id = a.company_id
    WHERE lower(regexp_replace(COALESCE(a.icp, ''), '[[:space:]]+', '', 'g')) = $1
       OR lower(regexp_replace(COALESCE(a.app_icp, ''), '[[:space:]]+', '', 'g')) = $1
       OR a.company_id IN (SELECT company_id FROM matched_companies)
    UNION ALL
    SELECT 'domain', cs.domain, cs.domain, '', mc.name
    FROM company_scope cs
    JOIN matched_companies mc ON mc.company_id = cs.company_id
    WHERE cs.kind = 'domain'
)
SELECT type, domain, root_domain, ip, company_name
FROM matched
WHERE domain <> ''
ORDER BY domain
LIMIT $2`, normalizedICP, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ICPAssetRow, 0)
	for rows.Next() {
		var r ICPAssetRow
		if err := rows.Scan(&r.Type, &r.Domain, &r.RootDomain, &r.IP, &r.CompanyName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}