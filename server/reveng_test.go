package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRevEngHelpers 覆盖逆向管理的纯函数:十六进制 dump / 模式解析 / 字节搜索 / 字符串提取。
func TestRevEngHelpers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.bin")
	data := []byte("MZ\x90\x00hello-upx0\x00\x00")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	pat, err := parseHexPattern("4D 5A-90")
	if err != nil {
		t.Fatalf("parseHexPattern: %v", err)
	}
	hits, scanned, err := searchPattern(path, pat, 10)
	if err != nil {
		t.Fatalf("searchPattern: %v", err)
	}
	if len(hits) != 1 || hits[0] != 0 || scanned != int64(len(data)) {
		t.Fatalf("hits=%v scanned=%d", hits, scanned)
	}

	strs := extractStrings([]byte("abcd\x00xxABCD\x00\x00\x00"), 0, 4, 10, true, true)
	if len(strs) < 2 {
		t.Fatalf("extractStrings=%v", strs)
	}
	if strs[0].Value != "abcd" || strs[0].Enc != "ascii" {
		t.Fatalf("strs[0]=%+v", strs[0])
	}

	dump := hexDumpText([]byte{0x4D, 0x5A, 0x41}, 0)
	if !strings.HasPrefix(dump, "00000000  4D 5A 41 ") || !strings.Contains(dump, "|MZA|") {
		t.Fatalf("hexDumpText=%q", dump)
	}
}

// TestPEImportsGroupedByLibrary 校验 PE 导入表的库名/符号分组方向
// (debug/pe 的 ImportedSymbols 返回 "符号:库名")。
func TestPEImportsGroupedByLibrary(t *testing.T) {
	path := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if _, err := os.Stat(path); err != nil {
		t.Skip("cmd.exe 不存在,跳过")
	}
	if got := sniffBinaryType(path); !strings.Contains(got, "PE") {
		t.Fatalf("sniffBinaryType = %q, want PE", got)
	}
	info, err := parseBinaryHeaders(path)
	if err != nil {
		t.Fatalf("parseBinaryHeaders: %v", err)
	}
	m, ok := info.(map[string]any)
	if !ok {
		t.Fatalf("unexpected type %T", info)
	}
	imports, ok := m["imports"].(map[string][]string)
	if !ok || len(imports) == 0 {
		t.Fatalf("imports 缺失或类型不对: %#v", m["imports"])
	}
	for lib := range imports {
		if strings.HasSuffix(strings.ToLower(lib), ".dll") {
			return
		}
	}
	t.Fatalf("imports 的 key 不是 DLL 库名: %#v", imports)
}