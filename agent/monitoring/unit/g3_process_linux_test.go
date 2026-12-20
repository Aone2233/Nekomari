//go:build linux

package monitoring

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// createFakeProcDir writes n numeric entries plus the non-numeric ones a real
// /proc carries, so a scale test exercises the PID filter as well as the scan.
func createFakeProcDir(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	for i := 0; i < n; i++ {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("%d", 1000+i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"cpuinfo", "meminfo", "self", "1abc", "sys"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// G3 scale gate: 5,000 processes must be counted correctly, and the scan must
// not allocate per entry. Before the getdents scan this took 1.31 ms and one
// DirEntry per process (~10,000 allocations).
func TestProcessCountAt5000Processes(t *testing.T) {
	dir := createFakeProcDir(t, 5000)
	old := flags.HostProc
	flags.HostProc = dir
	t.Cleanup(func() { flags.HostProc = old })

	if got := ProcessCount(); got != 5000 {
		t.Fatalf("ProcessCount = %d, want 5000", got)
	}
	if got := countNumericProcEntriesReadDir(dir); got != 5000 {
		t.Fatalf("reference walker = %d, want 5000; the two paths disagree", got)
	}

	allocs := testing.AllocsPerRun(3, func() { ProcessCount() })
	if allocs > 64 {
		t.Fatalf("counting 5,000 processes allocates %.0f objects per call; the scan buffer must stay pooled", allocs)
	}
}

// The scan must agree with the pre-G3 walker on the real /proc, not just on a
// fixture: the fixture proves the filter, this proves the syscall path.
func TestProcessCountMatchesReferenceOnRealProc(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("getdents scan is Linux-only")
	}
	old := flags.HostProc
	flags.HostProc = ""
	t.Cleanup(func() { flags.HostProc = old })
	// /proc is live. A process that starts or exits between the two scans makes
	// them differ by one without either being wrong, which is what a CI runner
	// did: 174 against 175 on the same host, minutes after the same test passed
	// on another. A real disagreement between the syscall path and the walker
	// does not heal, so a bounded retry separates the two without accepting a
	// wrong count.
	var samples []string
	for attempt := 0; attempt < 20; attempt++ {
		got, want := ProcessCount(), countNumericProcEntriesReadDir("/proc")
		if got == want {
			return
		}
		samples = append(samples, fmt.Sprintf("%d/%d", got, want))
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("ProcessCount never matched the reference walker in 20 attempts: %v", samples)
}

func BenchmarkProcessCount5000(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 5000; i++ {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("%d", 1000+i)), 0o755); err != nil {
			b.Fatal(err)
		}
	}
	old := flags.HostProc
	flags.HostProc = dir
	b.Cleanup(func() { flags.HostProc = old })
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ProcessCount()
	}
}

func BenchmarkProcessCount5000ReadDir(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 5000; i++ {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("%d", 1000+i)), 0o755); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		countNumericProcEntriesReadDir(dir)
	}
}
