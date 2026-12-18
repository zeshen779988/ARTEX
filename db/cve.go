// cve.go 是公开 CVE 漏洞信息的本地镜像库(schema.sql §N)。设计意图:
// agent 打站时拿到指纹(product/version/CVE id)后能立刻比对公开漏洞——
// 命中只作为「假设」返回,是否成立仍必须由 worker 实际触发验证(见 worker 提示词)。
// 数据来源是 NVD 2.0 API,由 server/cve.go 拉取后落库,离线可用。
package db

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// CVEEntry 是一条公开漏洞记录。CPE 保存 NVD configurations 里的 criteria 串
// (如 cpe:2.3:a:apache:log4j:*:*:*:*:*:*:*:*),用于按产品/版本粗筛。
type CVEEntry struct {
	CVEID        string          `json:"cve_id"`
	Description  string          `json:"description"`
	Published    *time.Time      `json:"published,omitempty"`
	LastModified *time.Time      `json:"last_modified,omitempty"`
	CVSSScore    float64         `json:"cvss_score"`
	Severity     string          `json:"severity"`
	CPE          []string        `json:"cpe"`
	Refs         []string        `json:"refs"`
	Source       string          `json:"source"`
	Raw          json.RawMessage `json:"-"`
	UpdatedAt    time.Time       `json:"updated_at"`
	// LocalOnly 为 true 表示仅本机库命中、未做在线补全(便于前端提示「离线结果」)。
	LocalOnly bool `json:"local_only"`
}

const cveCols = `cve_id, description, published, last_modified, cvss_score, severity, cpe, refs, source`

const cveUpsertSQL = `
INSERT INTO cve_entries(cve_id, description, published, last_modified, cvss_score, severity, cpe, refs, source, raw)
VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9,$10::jsonb)
ON CONFLICT (cve_id) DO UPDATE SET
    description   = EXCLUDED.description,
    published     = EXCLUDED.published,
    last_modified = EXCLUDED.last_modified,
    cvss_score    = EXCLUDED.cvss_score,
    severity      = EXCLUDED.severity,
    cpe           = EXCLUDED.cpe,
    refs          = EXCLUDED.refs,
    source        = EXCLUDED.source,
    raw           = EXCLUDED.raw,
    updated_at    = now()`

// UpsertCVE 写入或更新一条记录(NVD 每条都是权威原文,直接覆盖)。
func (d *DB) UpsertCVE(e *CVEEntry) error {
	cpe, _ := json.Marshal(e.CPE)
	refs, _ := json.Marshal(e.Refs)
	raw := e.Raw
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	source := e.Source
	if source == "" {
		source = "nvd"
	}
	_, err := d.Exec(cveUpsertSQL,
		e.CVEID, e.Description, e.Published, e.LastModified, e.CVSSScore, e.Severity,
		string(cpe), string(refs), source, string(raw))
	return err
}

// UpsertCVEs 批量写入(一个事务,失败整体回滚,避免半截镜像)。
func (d *DB) UpsertCVEs(entries []*CVEEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, e := range entries {
		cpe, _ := json.Marshal(e.CPE)
		refs, _ := json.Marshal(e.Refs)
		raw := e.Raw
		if len(raw) == 0 {
			raw = json.RawMessage("{}")
		}
		source := e.Source
		if source == "" {
			source = "nvd"
		}
		if _, err := tx.Exec(cveUpsertSQL,
			e.CVEID, e.Description, e.Published, e.LastModified, e.CVSSScore, e.Severity,
			string(cpe), string(refs), source, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CVEFilter 是列表/检索条件。Keyword 走 description + cpe 的 ILIKE 模糊匹配;
// Product 单独命中 CPE 里的产品段(如 apache、nginx),避免只在描述里碰运气。
// Sort: "" 默认按 CVSS 排序; "latest" 按发布时间倒序(页面打开时看最新漏洞)。
type CVEFilter struct {
	Keyword  string
	Product  string
	Severity string
	Sort     string
	Limit    int
	Offset   int
}

// SearchCVEs 按条件检索本地镜像,按 CVSS 与服务端时间倒序返回。
func (d *DB) SearchCVEs(f CVEFilter) ([]*CVEEntry, int, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	var where []string
	var args []any
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		args = append(args, "%"+kw+"%")
		ph := "$" + strconv.Itoa(len(args))
		where = append(where, "(description ILIKE "+ph+" OR cve_id ILIKE "+ph+" OR cpe::text ILIKE "+ph+")")
	}
	if p := strings.TrimSpace(f.Product); p != "" {
		args = append(args, "%"+p+"%")
		where = append(where, "cpe::text ILIKE $"+strconv.Itoa(len(args)))
	}
	if sev := strings.TrimSpace(f.Severity); sev != "" && !strings.EqualFold(sev, "all") {
		args = append(args, sev)
		where = append(where, "lower(severity) = lower($"+strconv.Itoa(len(args))+")")
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := d.QueryRow(`SELECT count(*) FROM cve_entries`+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	args = append(args, limit, offset)
	order := ` ORDER BY cvss_score DESC, COALESCE(last_modified, published) DESC NULLS LAST, cve_id`
	if strings.EqualFold(f.Sort, "latest") {
		order = ` ORDER BY COALESCE(published, last_modified) DESC NULLS LAST, cvss_score DESC, cve_id`
	}
	rows, err := d.Query(`SELECT `+cveCols+` FROM cve_entries`+clause+order+
		` LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*CVEEntry{}
	for rows.Next() {
		e, err := scanCVERow(rows)
		if err != nil {
			return nil, 0, err
		}
		e.LocalOnly = true
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// GetCVE 按 id 取一条本地记录。
func (d *DB) GetCVE(id string) (*CVEEntry, error) {
	row := d.QueryRow(`SELECT `+cveCols+` FROM cve_entries WHERE upper(cve_id)=upper($1)`, strings.TrimSpace(id))
	e, err := scanCVERow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	e.LocalOnly = true
	return e, nil
}

// DeleteCVE 删除本地记录。
func (d *DB) DeleteCVE(id string) (int64, error) {
	res, err := d.Exec(`DELETE FROM cve_entries WHERE upper(cve_id)=upper($1)`, strings.TrimSpace(id))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CVECount 返回本地镜像条数。
func (d *DB) CVECount() (int, error) {
	var n int
	err := d.QueryRow(`SELECT count(*) FROM cve_entries`).Scan(&n)
	return n, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanCVERow(r rowScanner) (*CVEEntry, error) {
	var (
		e      CVEEntry
		pub    sql.NullTime
		mod    sql.NullTime
		cpe    sql.NullString
		refs   sql.NullString
		source sql.NullString
	)
	if err := r.Scan(&e.CVEID, &e.Description, &pub, &mod, &e.CVSSScore, &e.Severity, &cpe, &refs, &source); err != nil {
		return nil, err
	}
	if pub.Valid {
		t := pub.Time
		e.Published = &t
	}
	if mod.Valid {
		t := mod.Time
		e.LastModified = &t
	}
	if cpe.Valid && cpe.String != "" {
		_ = json.Unmarshal([]byte(cpe.String), &e.CPE)
	}
	if refs.Valid && refs.String != "" {
		_ = json.Unmarshal([]byte(refs.String), &e.Refs)
	}
	e.Source = source.String
	if e.CPE == nil {
		e.CPE = []string{}
	}
	if e.Refs == nil {
		e.Refs = []string{}
	}
	return &e, nil
}
