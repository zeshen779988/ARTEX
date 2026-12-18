package server

import (
	"log"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"
)

// secureKeyFilePermissions restricts a secret file (jwt.key / gate.key) to
// SYSTEM and Administrators (plus the current user when different).
//
// os.WriteFile(0600) does not control Windows ACLs: the file inherits the
// parent directory's ACEs, which typically grant Authenticated Users modify —
// anybody with an interactive logon could swap the key that signs sessions and
// derives the credential-encryption secret. icacls with well-known SIDs is
// locale-proof; best-effort (log on failure, never block startup) and
// idempotent, so existing installs get tightened on the next boot too.
func secureKeyFilePermissions(path string) {
	if runtime.GOOS != "windows" {
		_ = os.Chmod(path, 0o600)
		return
	}
	if _, err := os.Stat(path); err != nil {
		return
	}
	args := []string{path, "/inheritance:r", "/grant:r", "*S-1-5-18:(F)", "*S-1-5-32-544:(F)"}
	if u, err := user.Current(); err == nil && u.Username != "" {
		name := strings.ToUpper(u.Username)
		if name != "SYSTEM" && name != `NT AUTHORITY\SYSTEM` {
			args = append(args, u.Username+":(F)")
		}
	}
	if out, err := exec.Command("icacls", args...).CombinedOutput(); err != nil {
		log.Printf("[security] 收紧密钥文件 ACL 失败 %s: %v (%s)", path, err, strings.TrimSpace(string(out)))
	}
}