package monitoring

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"

	pkg_flags "github.com/Aone2233/nekomari/agent/cmd/flags"
)

// The boot id cannot change while the process lives, but the hash was
// recomputed from /proc on every report (measured 9.4 us and 11 allocations per
// 5 s cycle). Cache it per proc root so a test that switches flags.HostProc
// still reads its own file.
var bootIDState struct {
	sync.Mutex
	root string
	hash string
}

// bootIDReadHook is nil in production; tests use it to count reads.
var bootIDReadHook func()

// BootIDHash returns a hash of the Linux boot id, or an empty string when it is
// unavailable. The raw id is never sent: it is a stable fingerprint that has no
// monitoring value beyond change detection.
func BootIDHash() string {
	root := pkg_flags.GlobalConfig.HostProc
	if root == "" {
		root = "/proc"
	}
	bootIDState.Lock()
	defer bootIDState.Unlock()
	if bootIDState.hash != "" && bootIDState.root == root {
		return bootIDState.hash
	}
	if bootIDReadHook != nil {
		bootIDReadHook()
	}
	data, err := os.ReadFile(filepath.Join(root, "sys", "kernel", "random", "boot_id"))
	if err != nil {
		// A failed read is not cached: the next report may succeed.
		return ""
	}
	id := strings.TrimSpace(string(data))
	if id == "" || len(id) > 128 {
		return ""
	}
	// Sixteen hex characters, not the whole digest: the value is only ever
	// compared for equality (the panel counts a restart when it changes), and 64
	// hex characters were 50 B of every report after compression — the one field
	// that a deflate pass cannot shrink, because a hash never repeats.
	sum := sha256.Sum256([]byte(id))
	bootIDState.root, bootIDState.hash = root, hex.EncodeToString(sum[:8])
	return bootIDState.hash
}
