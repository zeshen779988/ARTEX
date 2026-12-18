package server

import (
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// buildToolCatalog renders the "installed tools" block injected into worker
// prompts. Directories: <dataDir>/tools plus every ARTEX_EXTRA_PATH entry (the
// operator's own tool bin, e.g. E:\Pentest\bin). Names are listed (capped) with
// their absolute directory, so the model can call them directly instead of
// assuming a Kali layout or hand-writing a replacement script.
func buildToolCatalog(dataDir string) string {
	dirs := make([]string, 0, 4)
	if dataDir != "" {
		dirs = append(dirs, filepath.Join(dataDir, "tools"))
	}
	for _, d := range filepath.SplitList(os.Getenv("ARTEX_EXTRA_PATH")) {
		if t := strings.TrimSpace(d); t != "" {
			dirs = append(dirs, t)
		}
	}
	var sections []string
	for _, dir := range dirs {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			// Strip a Windows .exe suffix for readability; the model can still run
			// the bare name (PATHEXT) or the full file name.
			names = append(names, strings.TrimSuffix(name, ".exe"))
		}
		if len(names) == 0 {
			continue
		}
		log.Printf("[tool-catalog] %s: %d 个可执行文件", dir, len(names))
		sort.Strings(names)
		shown := names
		more := 0
		if len(shown) > 48 {
			more = len(shown) - 48
			shown = shown[:48]
		}
		line := "- " + dir + "：" + strings.Join(shown, "、")
		if more > 0 {
			line += " 等 " + strconv.Itoa(more) + " 个"
		}
		sections = append(sections, line)
	}
	if len(sections) == 0 {
		return ""
	}
	return "**本机已安装工具（目录已加入 PATH，直接用 Bash 调用；不要手写同类脚本）**：\n" + strings.Join(sections, "\n")
}