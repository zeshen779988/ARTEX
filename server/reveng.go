// reveng.go 实现「逆向管理」这一级能力:
//
//	1. REST:上传二进制(exe/dll/elf/apk…)→ 落盘 + 元数据入库;十六进制分页读取;
//	   为某个上传文件确保一个 reverse_analyst 专属会话(首次自动开始初步分析);
//	2. 五个 host 工具绑给 reverse_analyst:文件信息 / 十六进制切片 / 字符串提取 /
//	   字节特征搜索 / PE-ELF-Mach-O 结构解析。全部只读,文件都在本机磁盘。
//
// 与 server/reverse.go(期 5 反弹 shell 监听)无关,命名 reveng 以示区分。
package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/intercept"
	actool "github.com/Autumn-27/norma/tool"
)

// maxReverseUpload caps a single binary upload (memory + disk spill).
const maxReverseUpload = 512 << 20 // 512 MiB

// maxReverseHexRead caps one hex REST slice / agent hex dump.
const maxReverseHexRead = 16 << 10 // 16 KiB

// ---- REST ----

// pgListReverseSessions 返回最近的上传记录(页面右侧历史列表)。
func (s *Server) pgListReverseSessions(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	items, err := pg.ListReverseSessions(atoiDefault(r.URL.Query().Get("size"), 50))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"sessions": items})
}

// pgCreateReverseSession 接收一个二进制上传:落盘、算 SHA-256、识别类型、入库。
// 十六进制在页面上单独分页读取(见 pgReverseSessionHex)。
func (s *Server) pgCreateReverseSession(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxReverseUpload)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, 400, "解析上传失败或超出大小限制(512MB): "+err.Error())
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, 400, "缺少上传文件(表单字段 file)")
		return
	}
	defer f.Close()

	name := sanitizeReverseName(hdr.Filename)
	dir := filepath.Join(s.m.dir, "reverse", randToken())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeErr(w, 500, "建目录失败: "+err.Error())
		return
	}
	dest := filepath.Join(dir, name)
	out, err := os.Create(dest)
	if err != nil {
		writeErr(w, 500, "创建文件失败: "+err.Error())
		return
	}
	hasher := sha256.New()
	size, err := io.Copy(out, io.TeeReader(f, hasher))
	closeErr := out.Close()
	if err != nil || closeErr != nil {
		_ = os.RemoveAll(dir)
		writeErr(w, 500, "保存文件失败: "+errors.Join(err, closeErr).Error())
		return
	}

	rec, err := pg.CreateReverseSession(name, size, hex.EncodeToString(hasher.Sum(nil)), sniffBinaryType(dest), dest)
	if err != nil {
		_ = os.RemoveAll(dir)
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, rec)
}

// pgDeleteReverseSession 删除一条上传记录,连同磁盘文件一起回收。
func (s *Server) pgDeleteReverseSession(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "bad session id")
		return
	}
	rec, err := pg.GetReverseSession(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if rec == nil {
		writeErr(w, 404, "逆向记录不存在")
		return
	}
	if n, err := pg.DeleteReverseSession(id); err != nil {
		writeErr(w, 500, err.Error())
		return
	} else if n > 0 {
		// 文件放在 <m.dir>/reverse/<token>/ 下,删 token 目录即可。
		_ = os.RemoveAll(filepath.Dir(rec.FilePath))
	}
	writeJSON(w, 200, map[string]any{"deleted": 1})
}

// pgReverseSessionHex 分页读取文件十六进制(默认 8KB,单次上限 64KB)。
func (s *Server) pgReverseSessionHex(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "bad session id")
		return
	}
	rec, err := pg.GetReverseSession(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if rec == nil {
		writeErr(w, 404, "逆向记录不存在")
		return
	}
	offset := int64(atoiDefault(r.URL.Query().Get("offset"), 0))
	if offset < 0 {
		offset = 0
	}
	length := atoiDefault(r.URL.Query().Get("length"), 8192)
	if length <= 0 || length > 65536 {
		length = 8192
	}
	data, err := readFileAt(rec.FilePath, offset, length)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"id":     rec.ID,
		"offset": offset,
		"size":   rec.FileSize,
		"length": len(data),
		"data":   base64.StdEncoding.EncodeToString(data),
	})
}

// pgEnsureReverseConversation 返回该上传文件绑定的逆向分析会话;首次调用会新建
// 会话并在后台自动开始一轮初步分析(transcript 已有首条用户消息)。
func (s *Server) pgEnsureReverseConversation(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok || id <= 0 {
		writeErr(w, 400, "bad session id")
		return
	}
	a, err := pg.GetAgentByKey(db.ReverseAnalystAgentKey)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if a == nil || !a.Enabled {
		writeErr(w, 409, "逆向分析 Agent 不存在或未启用，请在 Agent 配置里启用 reverse_analyst")
		return
	}
	if s.resolveChatAgent(&db.Conversation{AgentKey: a.Key}) == nil {
		writeErr(w, 503, s.chatUnavailableReason())
		return
	}
	if s.ctx.Err() != nil {
		writeErr(w, 503, "服务正在停止")
		return
	}

	sess, conv, created, err := pg.EnsureReverseConversation(s.ctx, id)
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	if created {
		busyKey := s.convBusyKey(conv.ID)
		s.chatMu.Lock()
		s.chatBusy[busyKey] = true
		s.chatMu.Unlock()
		s.runConversation(conv, sess.InitialMessage(), busyKey)
	}
	code := http.StatusOK
	if created {
		code = http.StatusAccepted
	}
	writeJSON(w, code, map[string]any{"session": sess, "conversation": conv, "created": created})
}

// ---- agent 工具(绑给 reverse_analyst) ----

// reverseSessionForConv 解析当前运行会话绑定的上传记录。归属来自运行期会话
// 上下文,工具参数无法指向别的文件。
func (s *Server) reverseSessionForConv(ctx context.Context) (*db.ReverseSession, error) {
	sess, err := s.m.pg.ReverseSessionForConversation(ctx, intercept.ConvIDFromContext(ctx))
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, errors.New("当前会话未绑定逆向文件，请从逆向管理页面上传文件后发起分析")
	}
	return sess, nil
}

// revEngTools 是 reverse_analyst 专用的五个只读 host 工具。
func (s *Server) revEngTools() []actool.CoreTool {
	return []actool.CoreTool{
		s.toolGetReverseFileInfo(),
		s.toolReadReverseHex(),
		s.toolExtractReverseStrings(),
		s.toolSearchReversePattern(),
		s.toolParseBinaryHeaders(),
	}
}

func (s *Server) toolGetReverseFileInfo() actool.CoreTool {
	return roTool("get_reverse_file_info",
		"读取当前逆向会话绑定文件的信息:文件名、大小、SHA-256、类型识别、开头 1KB 十六进制。无参数,只能读本会话的文件。",
		objSchema(map[string]any{}),
		func(ctx context.Context, _ json.RawMessage) (actool.Result, error) {
			sess, err := s.reverseSessionForConv(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			head, err := readFileAt(sess.FilePath, 0, 1024)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(map[string]any{
				"file_name":   sess.FileName,
				"file_size":   sess.FileSize,
				"file_size_h": humanBytes(sess.FileSize),
				"sha256":      sess.SHA256,
				"file_type":   sess.FileType,
				"head_hex":    hexDumpText(head, 0),
			})
		})
}

func (s *Server) toolReadReverseHex() actool.CoreTool {
	return roTool("read_reverse_hex",
		"按偏移读取文件的十六进制切片(单次最多 16KB)。offset 从 0 开始;数据量大时分段读。",
		objSchema(map[string]any{
			"offset": map[string]any{"type": "integer", "description": "起始偏移(字节,从 0 开始)"},
			"length": map[string]any{"type": "integer", "description": "读取长度(字节,默认 2048,最大 16384)"},
		}, "offset"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			sess, err := s.reverseSessionForConv(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			offset := intFromRaw(in, "offset", 0)
			if offset < 0 {
				offset = 0
			}
			length := int(intFromRaw(in, "length", 2048))
			if length <= 0 || length > maxReverseHexRead {
				length = 2048
			}
			data, err := readFileAt(sess.FilePath, offset, length)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(map[string]any{
				"offset":  offset,
				"length":  len(data),
				"hexdump": hexDumpText(data, offset),
			})
		})
}

func (s *Server) toolExtractReverseStrings() actool.CoreTool {
	return roTool("extract_reverse_strings",
		"从文件指定范围提取字符串(ASCII + UTF-16LE),找 URL/IP/路径/注册表/命令行/报错/版本信息用。"+
			"单次最多扫描 16MB,大文件用 offset/length 分段。",
		objSchema(map[string]any{
			"min_len": map[string]any{"type": "integer", "description": "最短字符串长度,默认 4"},
			"limit":   map[string]any{"type": "integer", "description": "最多返回条数,默认 200,最大 2000"},
			"offset":  map[string]any{"type": "integer", "description": "起始偏移,默认 0"},
			"length":  map[string]any{"type": "integer", "description": "扫描长度,默认整文件(单次最多 16MB)"},
			"encoding": map[string]any{
				"type": "string", "enum": []string{"ascii", "utf16le", "both"},
				"description": "提取哪种编码,默认 both",
			},
		}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			sess, err := s.reverseSessionForConv(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			minLen := int(intFromRaw(in, "min_len", 4))
			if minLen < 2 {
				minLen = 2
			}
			if minLen > 32 {
				minLen = 32
			}
			limit := int(intFromRaw(in, "limit", 200))
			if limit <= 0 || limit > 2000 {
				limit = 200
			}
			offset := intFromRaw(in, "offset", 0)
			if offset < 0 {
				offset = 0
			}
			length := intFromRaw(in, "length", 16<<20)
			const scanCap = 16 << 20
			if length <= 0 || length > scanCap {
				length = scanCap
			}
			enc := strings.TrimSpace(stringArg(in, "encoding"))
			wantASCII, wantUTF16 := true, true
			switch enc {
			case "ascii":
				wantUTF16 = false
			case "utf16le":
				wantASCII = false
			}
			data, err := readFileAt(sess.FilePath, offset, int(length))
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			truncated := int64(len(data)) == length && offset+length < sess.FileSize
			hits := extractStrings(data, offset, minLen, limit, wantASCII, wantUTF16)
			return jsonResult(map[string]any{
				"offset":       offset,
				"scanned":      len(data),
				"file_size":    sess.FileSize,
				"truncated":    truncated,
				"count":        len(hits),
				"strings":      hits,
				"discipline":   "以上是工具真实提取的字符串;引用时带上 offset。",
				"suggestion":   "没找到目标字符串时,换 offset/length 区间或降低 min_len 再扫。",
			})
		})
}

func (s *Server) toolSearchReversePattern() actool.CoreTool {
	return roTool("search_reverse_pattern",
		"按十六进制字节特征全文件搜索(如 \"4D 5A\"、\"55 50 58 30\" 即 UPX0、加密常量表),返回命中偏移与上下文十六进制。",
		objSchema(map[string]any{
			"pattern":  strParam("十六进制字节串,可带空格/逗号/0x 前缀,如 \"4D 5A 90 00\"(2~64 字节)"),
			"max_hits": map[string]any{"type": "integer", "description": "最多返回命中数,默认 20,最大 100"},
		}, "pattern"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			sess, err := s.reverseSessionForConv(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			pat, err := parseHexPattern(stringArg(in, "pattern"))
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			maxHits := int(intFromRaw(in, "max_hits", 20))
			if maxHits <= 0 || maxHits > 100 {
				maxHits = 20
			}
			hits, scanned, err := searchPattern(sess.FilePath, pat, maxHits)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			type hit struct {
				Offset  int64  `json:"offset"`
				Context string `json:"context_hex"`
			}
			out := make([]hit, 0, len(hits))
			f, ferr := os.Open(sess.FilePath)
			if ferr == nil {
				for _, off := range hits {
					start := off - 16
					if start < 0 {
						start = 0
					}
					ctxData, _ := readFileAtHandle(f, start, 48)
					out = append(out, hit{Offset: off, Context: hexDumpText(ctxData, start)})
				}
				_ = f.Close()
			} else {
				for _, off := range hits {
					out = append(out, hit{Offset: off})
				}
			}
			return jsonResult(map[string]any{
				"pattern_hex": hex.EncodeToString(pat),
				"scanned":     scanned,
				"file_size":   sess.FileSize,
				"hits":        out,
				"hit_count":   len(out),
				"note":        "命中数达到 max_hits 时搜索会提前结束(scanned < file_size 即提前)。",
			})
		})
}

func (s *Server) toolParseBinaryHeaders() actool.CoreTool {
	return roTool("parse_binary_headers",
		"解析 PE / ELF / Mach-O 结构:架构、子系统、入口点、编译时间、节区表、导入导出符号(有上限)。无参数。",
		objSchema(map[string]any{}),
		func(ctx context.Context, _ json.RawMessage) (actool.Result, error) {
			sess, err := s.reverseSessionForConv(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			info, err := parseBinaryHeaders(sess.FilePath)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(info)
		})
}

// seedReverseAnalystTools 把五个逆向工具 seed 进 tools 表并绑给 reverse_analyst。
func (s *Server) seedReverseAnalystTools() {
	if s.m == nil || s.m.pg == nil {
		return
	}
	bindings, _ := json.Marshal([]string{db.ReverseAnalystAgentKey})
	for _, t := range s.revEngTools() {
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.pg.SeedTool(t.Name(), t.Description(), schema, bindings); err != nil {
			log.Printf("[reverse_analyst] seed %s 失败: %v", t.Name(), err)
		}
	}
}

// ---- 二进制读取/解析辅助 ----

// sanitizeReverseName keeps a displayable file name: strips any path component and
// control characters, keeps it reasonably short. The bytes are stored under this
// name inside a random token dir, so uniqueness is guaranteed by the dir.
func sanitizeReverseName(raw string) string {
	name := filepath.Base(strings.TrimSpace(raw))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7F {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		name = "upload.bin"
	}
	if runes := []rune(name); len(runes) > 180 {
		name = string(runes[:180])
	}
	return name
}

func randToken() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// readFileAt reads up to length bytes at offset; returns the bytes actually read.
func readFileAt(path string, offset int64, length int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readFileAtHandle(f, offset, length)
}

func readFileAtHandle(f *os.File, offset int64, length int) ([]byte, error) {
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

// intFromRaw reads an integer-ish tool arg (number or numeric string) with a default.
func intFromRaw(in json.RawMessage, key string, def int64) int64 {
	var m map[string]json.RawMessage
	if json.Unmarshal(in, &m) != nil {
		return def
	}
	raw, ok := m[key]
	if !ok {
		return def
	}
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return int64(f)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			return v
		}
	}
	return def
}

func stringArg(in json.RawMessage, key string) string {
	var m map[string]string
	if json.Unmarshal(in, &m) == nil {
		return m[key]
	}
	return ""
}

// hexDumpText renders data as canonical hexdump lines (offset | 16 bytes | ascii).
func hexDumpText(data []byte, base int64) string {
	var b strings.Builder
	for i := 0; i < len(data); i += 16 {
		end := i + 16
		if end > len(data) {
			end = len(data)
		}
		fmt.Fprintf(&b, "%08x  ", base+int64(i))
		for j := i; j < i+16; j++ {
			if j < end {
				fmt.Fprintf(&b, "%02X ", data[j])
			} else {
				b.WriteString("   ")
			}
			if j == i+7 {
				b.WriteByte(' ')
			}
		}
		b.WriteString(" |")
		for j := i; j < end; j++ {
			c := data[j]
			if c >= 0x20 && c <= 0x7E {
				b.WriteByte(c)
			} else {
				b.WriteByte('.')
			}
		}
		b.WriteString("|\n")
	}
	return b.String()
}

// parseHexPattern normalizes "4D 5A-90,0x00" → []byte.
func parseHexPattern(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	s = strings.NewReplacer(" ", "", "\t", "", "\n", "", ",", "", "-", "", ":", "").Replace(s)
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	if len(s)%2 != 0 {
		return nil, errors.New("十六进制长度必须为偶数(每字节两位)")
	}
	pat, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("不是合法十六进制: %v", err)
	}
	if len(pat) < 2 || len(pat) > 64 {
		return nil, errors.New("pattern 长度需在 2~64 字节之间")
	}
	return pat, nil
}

// searchPattern scans the whole file for pat; stops early at maxHits.
func searchPattern(path string, pat []byte, maxHits int) (hits []int64, scanned int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	var carry []byte
	var offset int64
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			window := make([]byte, 0, len(carry)+n)
			window = append(window, carry...)
			window = append(window, buf[:n]...)
			base := offset - int64(len(carry))
			start := 0
			for {
				idx := bytes.Index(window[start:], pat)
				if idx < 0 {
					break
				}
				hits = append(hits, base+int64(start+idx))
				if len(hits) >= maxHits {
					return hits, offset + int64(n), nil
				}
				start += idx + 1
			}
			keep := len(pat) - 1
			if keep > len(window) {
				keep = len(window)
			}
			carry = append(carry[:0], window[len(window)-keep:]...)
			offset += int64(n)
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return hits, offset, rerr
		}
	}
	return hits, offset, nil
}

type foundString struct {
	Offset int64  `json:"offset"`
	Enc    string `json:"enc"`
	Value  string `json:"value"`
}

// extractStrings pulls printable ASCII and UTF-16LE runs (>= minLen) out of data.
func extractStrings(data []byte, base int64, minLen, limit int, wantASCII, wantUTF16 bool) []foundString {
	out := make([]foundString, 0, min(limit, 256))
	emit := func(off int64, enc, val string) bool {
		if len(out) >= limit {
			return false
		}
		if runes := []rune(val); len(runes) > 400 {
			val = string(runes[:400]) + "…"
		}
		out = append(out, foundString{Offset: off, Enc: enc, Value: val})
		return true
	}
	if wantASCII {
		start := -1
		for i := 0; i <= len(data); i++ {
			printable := i < len(data) && data[i] >= 0x20 && data[i] <= 0x7E
			if printable && start < 0 {
				start = i
			}
			if !printable && start >= 0 {
				if i-start >= minLen && !emit(base+int64(start), "ascii", string(data[start:i])) {
					return out
				}
				start = -1
			}
		}
	}
	if wantUTF16 {
		i := 0
		for i+1 < len(data) {
			if data[i] >= 0x20 && data[i] <= 0x7E && data[i+1] == 0 {
				start := i
				j := i
				for j+1 < len(data) && data[j] >= 0x20 && data[j] <= 0x7E && data[j+1] == 0 {
					j += 2
				}
				n := (j - start) / 2
				if n >= minLen {
					chars := make([]byte, n)
					for k := 0; k < n; k++ {
						chars[k] = data[start+2*k]
					}
					if !emit(base+int64(start), "utf16le", string(chars)) {
						return out
					}
				}
				i = j
			} else {
				i++
			}
		}
	}
	return out
}

func peMachineName(m uint16) string {
	switch m {
	case 0x014c:
		return "x86 (i386)"
	case 0x8664:
		return "x86-64 (AMD64)"
	case 0xAA64:
		return "ARM64"
	case 0x01c0:
		return "ARM"
	case 0x01c4:
		return "ARMv7 (Thumb-2)"
	case 0x0200:
		return "IA64"
	case 0x5064:
		return "RISC-V 64"
	default:
		return fmt.Sprintf("machine 0x%X", m)
	}
}

func peSubsystemName(s uint16) string {
	switch s {
	case 1:
		return "NATIVE (驱动)"
	case 2:
		return "GUI (窗口程序)"
	case 3:
		return "CUI (控制台程序)"
	case 9:
		return "Windows CE GUI"
	case 10:
		return "EFI 应用"
	case 11:
		return "EFI 驱动"
	case 14:
		return "XBOX"
	default:
		return fmt.Sprintf("subsystem %d", s)
	}
}

// parseBinaryHeaders dispatches on magic and returns a structured summary.
func parseBinaryHeaders(path string) (any, error) {
	magic, err := readFileAt(path, 0, 16)
	if err != nil {
		return nil, err
	}
	if len(magic) >= 2 && magic[0] == 'M' && magic[1] == 'Z' {
		return parsePEHeaders(path)
	}
	if len(magic) >= 4 && bytes.Equal(magic[:4], []byte{0x7F, 'E', 'L', 'F'}) {
		return parseELFHeaders(path)
	}
	if isMachOMagic(magic) {
		return parseMachOHeaders(path)
	}
	return nil, errors.New("不是 PE / ELF / Mach-O 文件,无法解析头结构;可先用 get_reverse_file_info 与 read_reverse_hex 看原始字节")
}

func isMachOMagic(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	cases := [][4]byte{
		{0xFE, 0xED, 0xFA, 0xCE}, {0xCE, 0xFA, 0xED, 0xFE},
		{0xFE, 0xED, 0xFA, 0xCF}, {0xCF, 0xFA, 0xED, 0xFE},
	}
	for _, c := range cases {
		if b[0] == c[0] && b[1] == c[1] && b[2] == c[2] && b[3] == c[3] {
			return true
		}
	}
	return false
}

func parsePEHeaders(path string) (any, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, fmt.Errorf("PE 解析失败: %v", err)
	}
	defer f.Close()
	type section struct {
		Name           string `json:"name"`
		VirtualAddress uint32 `json:"virtual_address"`
		VirtualSize    uint32 `json:"virtual_size"`
		RawSize        uint32 `json:"raw_size"`
		RawOffset      uint32 `json:"raw_offset"`
		Characteristics uint32 `json:"characteristics"`
	}
	out := map[string]any{
		"format":     "PE",
		"machine":    peMachineName(f.FileHeader.Machine),
		"section_count": f.FileHeader.NumberOfSections,
	}
	if f.FileHeader.TimeDateStamp > 0 {
		out["compile_time"] = time.Unix(int64(f.FileHeader.TimeDateStamp), 0).UTC().Format("2006-01-02 15:04:05 UTC")
	}
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		out["format"] = "PE32"
		out["subsystem"] = peSubsystemName(oh.Subsystem)
		out["entry_point"] = fmt.Sprintf("RVA 0x%X", oh.AddressOfEntryPoint)
		out["image_base"] = fmt.Sprintf("0x%X", oh.ImageBase)
	case *pe.OptionalHeader64:
		out["format"] = "PE32+"
		out["subsystem"] = peSubsystemName(oh.Subsystem)
		out["entry_point"] = fmt.Sprintf("RVA 0x%X", oh.AddressOfEntryPoint)
		out["image_base"] = fmt.Sprintf("0x%X", oh.ImageBase)
	}
	secs := make([]section, 0, len(f.Sections))
	for _, s := range f.Sections {
		secs = append(secs, section{
			Name: s.Name, VirtualAddress: s.VirtualAddress, VirtualSize: s.VirtualSize,
			RawSize: s.Size, RawOffset: s.Offset, Characteristics: s.Characteristics,
		})
	}
	out["sections"] = secs

	const maxImports = 400
	imports := map[string][]string{}
	total := 0
	// Go 的 pe.ImportedSymbols 返回 "符号名:库名"（debug/pe 源码里是 fn+":"+dll）。
	if syms, err := f.ImportedSymbols(); err == nil {
		for _, s := range syms {
			name, lib := s, "?"
			if i := strings.IndexByte(s, ':'); i > 0 {
				name, lib = s[:i], s[i+1:]
			}
			if total >= maxImports {
				out["imports_truncated"] = true
				break
			}
			imports[lib] = append(imports[lib], name)
			total++
		}
	} else {
		out["imports_error"] = err.Error()
	}
	out["imports"] = imports
	return out, nil
}

func parseELFHeaders(path string) (any, error) {
	f, err := elf.Open(path)
	if err != nil {
		return nil, fmt.Errorf("ELF 解析失败: %v", err)
	}
	defer f.Close()
	type section struct {
		Name string `json:"name"`
		Addr uint64 `json:"addr"`
		Size uint64 `json:"size"`
	}
	out := map[string]any{
		"format":     "ELF",
		"class":      f.Class.String(),
		"data":       f.Data.String(),
		"machine":    f.Machine.String(),
		"type":       f.Type.String(),
		"entry_point": fmt.Sprintf("0x%X", f.Entry),
	}
	if interp := f.Section(".interp"); interp != nil {
		if data, err := interp.Data(); err == nil {
			out["interpreter"] = strings.TrimRight(string(data), "\x00")
		}
	}
	secs := make([]section, 0, len(f.Sections))
	for i, s := range f.Sections {
		if i >= 80 {
			out["sections_truncated"] = true
			break
		}
		secs = append(secs, section{Name: s.Name, Addr: s.Addr, Size: s.Size})
	}
	out["sections"] = secs
	const maxImports = 200
	if syms, err := f.ImportedSymbols(); err == nil {
		if len(syms) > maxImports {
			syms = syms[:maxImports]
			out["imports_truncated"] = true
		}
		out["imports"] = syms
	}
	return out, nil
}

func parseMachOHeaders(path string) (any, error) {
	f, err := macho.Open(path)
	if err != nil {
		// 可能是 fat 通用二进制。
		if fat, ferr := macho.OpenFat(path); ferr == nil {
			defer fat.Close()
			arches := make([]map[string]string, 0, len(fat.Arches))
			for _, a := range fat.Arches {
				arches = append(arches, map[string]string{
					"cpu":  a.Cpu.String(),
					"type": a.Type.String(),
				})
			}
			return map[string]any{"format": "Mach-O (fat 通用二进制)", "arches": arches}, nil
		}
		return nil, fmt.Errorf("Mach-O 解析失败: %v", err)
	}
	defer f.Close()
	out := map[string]any{
		"format":         "Mach-O",
		"cpu":            f.Cpu.String(),
		"type":           f.Type.String(),
		"load_commands":  len(f.Loads),
		"section_count":  len(f.Sections),
	}
	names := make([]string, 0, len(f.Sections))
	for i, s := range f.Sections {
		if i >= 80 {
			out["sections_truncated"] = true
			break
		}
		names = append(names, s.Name)
	}
	out["sections"] = names
	return out, nil
}

// sniffBinaryType gives a short human label for the file_type column / UI badge.
func sniffBinaryType(path string) string {
	head, err := readFileAt(path, 0, 4096)
	if err != nil || len(head) == 0 {
		return "未知(空文件或读取失败)"
	}
	has := func(sig ...byte) bool { return len(head) >= len(sig) && bytes.Equal(head[:len(sig)], sig) }

	switch {
	case has('M', 'Z'):
		if f, err := pe.Open(path); err == nil {
			defer f.Close()
			kind := "PE"
			sub := ""
			switch oh := f.OptionalHeader.(type) {
			case *pe.OptionalHeader32:
				kind = "PE32"
				sub = peSubsystemName(oh.Subsystem)
			case *pe.OptionalHeader64:
				kind = "PE32+"
				sub = peSubsystemName(oh.Subsystem)
			}
			label := fmt.Sprintf("%s · %s", kind, peMachineName(f.FileHeader.Machine))
			if sub != "" {
				label += " · " + sub
			}
			return label
		}
		return "MZ (可能是 DOS/PE 可执行)"
	case has(0x7F, 'E', 'L', 'F'):
		if f, err := elf.Open(path); err == nil {
			defer f.Close()
			return fmt.Sprintf("ELF · %s · %s · %s", f.Class, f.Machine, f.Type)
		}
		return "ELF 二进制"
	case isMachOMagic(head):
		if f, err := macho.Open(path); err == nil {
			defer f.Close()
			return fmt.Sprintf("Mach-O · %s · %s", f.Cpu, f.Type)
		}
		if fat, err := macho.OpenFat(path); err == nil {
			fat.Close()
			return "Mach-O 通用二进制 (fat)"
		}
		return "Mach-O 二进制"
	case has('d', 'e', 'x', '\n'):
		return "DEX (Android Dalvik 字节码)"
	case has('P', 'K', 0x03, 0x04):
		if zr, err := zip.OpenReader(path); err == nil {
			defer zr.Close()
			apk, jar := false, false
			for i, zf := range zr.File {
				if i >= 200 {
					break
				}
				if zf.Name == "AndroidManifest.xml" || zf.Name == "classes.dex" {
					apk = true
				}
				if strings.HasSuffix(zf.Name, ".class") {
					jar = true
				}
			}
			switch {
			case apk:
				return "APK (Android 应用包)"
			case jar:
				return "JAR (Java 包)"
			}
		}
		return "ZIP 压缩包 (可能是 APK/JAR/DOCX)"
	case has(0xCA, 0xFE, 0xBA, 0xBE):
		if fat, err := macho.OpenFat(path); err == nil {
			fat.Close()
			return "Mach-O 通用二进制 (fat)"
		}
		return "Java class 字节码"
	case has(0x00, 'a', 's', 'm'):
		return "WebAssembly (wasm)"
	case has(0x1F, 0x8B):
		return "GZIP 压缩"
	case has(0xFD, '7', 'z', 'X', 'Z', 0x00):
		return "XZ 压缩"
	case has('B', 'Z', 'h'):
		return "BZIP2 压缩"
	case has('7', 'z', 0xBC, 0xAF, 0x27, 0x1C):
		return "7z 压缩"
	case has('R', 'a', 'r', '!', 0x1A, 0x07):
		return "RAR 压缩"
	case has('%', 'P', 'D', 'F'):
		return "PDF 文档"
	case has(0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1):
		return "OLE2 复合文档 (MSI/DOC/XLS)"
	case has(0x89, 'P', 'N', 'G'):
		return "PNG 图片"
	case has(0xFF, 0xD8, 0xFF):
		return "JPEG 图片"
	case has('S', 'Q', 'L', 'i', 't', 'e', ' ', 'f', 'o', 'r', 'm', 'a', 't', ' ', '3', 0x00):
		return "SQLite 数据库"
	case has(0xD4, 0xC3, 0xB2, 0xA1), has(0xA1, 0xB2, 0xC3, 0xD4):
		return "PCAP 抓包文件"
	case has('#', '!'):
		return "脚本 (#! shebang)"
	}

	// 文本判定:首 4KB 绝大多数是可打印字符就当文本(可能是十六进制文本)。
	printable := 0
	for _, c := range head {
		if c == '\n' || c == '\r' || c == '\t' || (c >= 0x20 && c <= 0x7E) {
			printable++
		}
	}
	if len(head) > 0 && float64(printable)/float64(len(head)) > 0.9 {
		return "纯文本 (可粘贴十六进制导入为二进制)"
	}
	return fmt.Sprintf("未知二进制 (magic % X)", head[:min(16, len(head))])
}