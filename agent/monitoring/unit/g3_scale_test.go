package monitoring

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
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
// not allocate per entry. Before the getdents scan this took 1.72 ms and one
// DirEntry per process (~5,300 allocations).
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

// G3 scale gate: 200 mounts must cost one statfs per physical mount, still be
// capped and sorted, and must not re-parse the table on the next report.
func TestDiskAt200Mounts(t *testing.T) {
	resetDiskPartitionCacheForTest()
	origParts, origStamp, origUsage := diskPartitionsFn, mountTableStampFn, diskUsageFn
	t.Cleanup(func() {
		diskPartitionsFn, mountTableStampFn, diskUsageFn = origParts, origStamp, origUsage
		resetDiskPartitionCacheForTest()
	})

	parts := make([]disk.PartitionStat, 0, 200)
	for i := 0; i < 100; i++ {
		parts = append(parts, disk.PartitionStat{
			Device: fmt.Sprintf("/dev/sd%d", i), Mountpoint: fmt.Sprintf("/mnt/disk%d", i), Fstype: "ext4",
		})
		parts = append(parts, disk.PartitionStat{
			Device: "tmpfs", Mountpoint: fmt.Sprintf("/run/virtual%d", i), Fstype: "tmpfs",
		})
	}

	parseCalls, usageCalls := 0, 0
	diskPartitionsFn = func(bool) ([]disk.PartitionStat, error) {
		parseCalls++
		return parts, nil
	}
	mountTableStampFn = func() string { return "200-mount-table" }
	diskUsageFn = func(mountpoint string) (*disk.UsageStat, error) {
		usageCalls++
		return &disk.UsageStat{Total: 1 << 40, Used: uint64(1000 + usageCalls), Fstype: "ext4"}, nil
	}

	first := Disk()
	if !first.Valid {
		t.Fatalf("disk report invalid: %+v", first)
	}
	if parseCalls != 1 {
		t.Fatalf("mount table parsed %d times, want 1", parseCalls)
	}
	if usageCalls != 100 {
		t.Fatalf("statfs calls = %d, want 100 (only the physical half)", usageCalls)
	}
	if len(first.Mounts) != 20 {
		t.Fatalf("mounts = %d, want the 20-mount cap", len(first.Mounts))
	}
	for i := 1; i < len(first.Mounts); i++ {
		if first.Mounts[i-1].Used < first.Mounts[i].Used {
			t.Fatalf("mounts are not sorted by used bytes: %d < %d", first.Mounts[i-1].Used, first.Mounts[i].Used)
		}
	}

	// The next report re-stats the file systems (usage changes) but must not
	// re-parse the mount table.
	second := Disk()
	if parseCalls != 1 {
		t.Fatalf("mount table re-parsed on the next report: %d parses", parseCalls)
	}
	if usageCalls != 200 {
		t.Fatalf("statfs calls = %d after the second report, want 200", usageCalls)
	}
	if !second.Valid || len(second.Mounts) != 20 {
		t.Fatalf("second report: %+v", second)
	}
}

// A mount table that changes must be re-parsed: the scale test above proves the
// reuse, this proves the reuse is not permanent.
func TestDiskReparsesWhenTheMountTableChanges(t *testing.T) {
	resetDiskPartitionCacheForTest()
	origParts, origStamp, origUsage := diskPartitionsFn, mountTableStampFn, diskUsageFn
	t.Cleanup(func() {
		diskPartitionsFn, mountTableStampFn, diskUsageFn = origParts, origStamp, origUsage
		resetDiskPartitionCacheForTest()
	})
	stamp := "before"
	diskPartitionsFn = func(bool) ([]disk.PartitionStat, error) {
		return []disk.PartitionStat{{Device: "/dev/sda", Mountpoint: "/mnt/a", Fstype: "ext4"}}, nil
	}
	mountTableStampFn = func() string { return stamp }
	diskUsageFn = func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 1 << 40, Used: 1 << 30, Fstype: "ext4"}, nil
	}
	parseCalls := 0
	inner := diskPartitionsFn
	diskPartitionsFn = func(all bool) ([]disk.PartitionStat, error) {
		parseCalls++
		return inner(all)
	}

	_ = Disk()
	stamp = "after"
	_ = Disk()
	if parseCalls != 2 {
		t.Fatalf("mount table parsed %d times across a table change, want 2", parseCalls)
	}
	_ = time.Now // keep the import stable if the test grows a clock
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
	if got, want := ProcessCount(), countNumericProcEntriesReadDir("/proc"); got != want {
		t.Fatalf("ProcessCount = %d, reference = %d", got, want)
	}
}
