package monitoring

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

// fakeHostProc points flags.HostProc at a temporary /proc and restores it after
// the test. It returns the directory so a test can add the files it needs.
func fakeHostProc(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := flags.HostProc
	flags.HostProc = dir
	t.Cleanup(func() { flags.HostProc = old })
	return dir
}

const meminfoLineSeparator = string(rune(10))

var fakeMeminfoLines = []string{
	"MemTotal:       16000000 kB",
	"MemFree:         2000000 kB",
	"MemAvailable:   12000000 kB",
	"Buffers:          300000 kB",
	"Cached:          5000000 kB",
	"SReclaimable:     100000 kB",
	"Shmem:             50000 kB",
	"SwapTotal:       4000000 kB",
	"SwapFree:        3000000 kB",
	"SwapCached:       100000 kB",
	"Zswap:             12345 kB",
}

func writeFakeMeminfo(t *testing.T, dir string) {
	t.Helper()
	body := strings.Join(fakeMeminfoLines, meminfoLineSeparator) + meminfoLineSeparator
	if err := os.WriteFile(filepath.Join(dir, "meminfo"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCpuStaticInfoBuildsOnce(t *testing.T) {
	resetCPUStaticCacheForTest()
	builds := 0
	cpuStaticBuildHook = func() { builds++ }
	t.Cleanup(func() {
		cpuStaticBuildHook = nil
		resetCPUStaticCacheForTest()
	})

	first := CpuStaticInfo()
	second := CpuStaticInfo()
	if builds != 1 {
		t.Fatalf("CpuStaticInfo rebuilt %d times, want 1", builds)
	}
	if first.CPUName != second.CPUName || first.CPUCores != second.CPUCores || first.CPUPhysicalCores != second.CPUPhysicalCores {
		t.Fatalf("cached CPU identity changed between calls: %+v vs %+v", first, second)
	}
	if first.CPUName == "" || first.CPUCores < 1 {
		t.Fatalf("cached CPU identity is empty: %+v", first)
	}
}

func TestBootIDHashIsCachedPerProcRoot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("boot_id is a Linux procfs file")
	}
	reads := 0
	bootIDReadHook = func() { reads++ }
	t.Cleanup(func() {
		bootIDReadHook = nil
		bootIDState.Lock()
		bootIDState.root, bootIDState.hash = "", ""
		bootIDState.Unlock()
	})

	dir := fakeHostProc(t)
	if err := os.MkdirAll(filepath.Join(dir, "sys", "kernel", "random"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sys", "kernel", "random", "boot_id"), []byte("boot-one"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := BootIDHash()
	second := BootIDHash()
	// Sixteen hex characters since the 2026-12-18 payload trim: the hash is only
	// compared for equality, and the full digest was 50 B of every report after
	// compression.
	if first == "" || len(first) != 16 {
		t.Fatalf("unexpected boot id hash %q", first)
	}
	if first != second {
		t.Fatalf("boot id hash changed between calls: %q vs %q", first, second)
	}
	if reads != 1 {
		t.Fatalf("boot id read %d times, want 1 (cached)", reads)
	}

	dir2 := fakeHostProc(t)
	if err := os.MkdirAll(filepath.Join(dir2, "sys", "kernel", "random"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "sys", "kernel", "random", "boot_id"), []byte("boot-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	third := BootIDHash()
	if third == "" || third == first {
		t.Fatalf("boot id hash did not follow the new proc root: %q", third)
	}
	if reads != 2 {
		t.Fatalf("boot id read %d times, want 2", reads)
	}
}

func TestDiskPartitionCacheReusesParsedMountTable(t *testing.T) {
	resetDiskPartitionCacheForTest()
	origPartitions, origStamp := diskPartitionsFn, mountTableStampFn
	calls := 0
	diskPartitionsFn = func(bool) ([]disk.PartitionStat, error) {
		calls++
		return []disk.PartitionStat{{Device: "/dev/test", Mountpoint: "/", Fstype: "ext4"}}, nil
	}
	stamp := "mounts-v1"
	mountTableStampFn = func() string { return stamp }
	t.Cleanup(func() {
		diskPartitionsFn, mountTableStampFn = origPartitions, origStamp
		resetDiskPartitionCacheForTest()
	})

	first, err := cachedPartitions(true)
	if err != nil || len(first) != 1 {
		t.Fatalf("first read: %v %v", first, err)
	}
	second, err := cachedPartitions(true)
	if err != nil || len(second) != 1 {
		t.Fatalf("second read: %v %v", second, err)
	}
	if calls != 1 {
		t.Fatalf("mount table parsed %d times, want 1 while the stamp is unchanged", calls)
	}

	stamp = "mounts-v2"
	if _, err := cachedPartitions(true); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("mount table parsed %d times after the stamp changed, want 2", calls)
	}

	stamp = ""
	for i := 0; i < 2; i++ {
		if _, err := cachedPartitions(true); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 4 {
		t.Fatalf("mount table parsed %d times with an unknown stamp, want 4 (never cached)", calls)
	}
}

func TestMemorySnapshotReadsProcMeminfoOnce(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc/meminfo")
	}
	dir := fakeHostProc(t)
	writeFakeMeminfo(t, dir)
	reads := 0
	meminfoReadHook = func() { reads++ }
	t.Cleanup(func() { meminfoReadHook = nil })

	snap := MemorySnapshot()
	if reads != 1 {
		t.Fatalf("MemorySnapshot parsed /proc/meminfo %d times, want 1", reads)
	}
	if snap.Ram.Total != 16000000*1024 {
		t.Fatalf("ram total = %d, want %d", snap.Ram.Total, 16000000*1024)
	}
	if snap.Ram.Mode != "htoplike" {
		t.Fatalf("ram mode = %q, want htoplike", snap.Ram.Mode)
	}
	if snap.Swap.Total != 4000000*1024 || snap.Swap.Used != (4000000-3000000-100000)*1024 {
		t.Fatalf("unexpected swap snapshot: %+v", snap.Swap)
	}
	if snap.Available == nil || *snap.Available != 12000000*1024 {
		t.Fatalf("available = %v, want %d", snap.Available, 12000000*1024)
	}
	if snap.Zswap == nil || *snap.Zswap != 12345*1024 {
		t.Fatalf("zswap = %v, want %d", snap.Zswap, 12345*1024)
	}
}

// The refactor must not change a single value: one parse has to produce exactly
// what the three individual readers produced.
func TestMemorySnapshotMatchesIndividualReaders(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc/meminfo")
	}
	dir := fakeHostProc(t)
	writeFakeMeminfo(t, dir)

	snap := MemorySnapshot()
	ram := Ram()
	swap := Swap()
	available, cached, buffers, zswap := MemoryDetails()

	if snap.Ram != ram {
		t.Fatalf("ram mismatch: snapshot %+v vs Ram() %+v", snap.Ram, ram)
	}
	if snap.Swap != swap {
		t.Fatalf("swap mismatch: snapshot %+v vs Swap() %+v", snap.Swap, swap)
	}
	equal := func(name string, a, b *int64) {
		t.Helper()
		if (a == nil) != (b == nil) || (a != nil && *a != *b) {
			t.Fatalf("%s mismatch: snapshot %v vs reader %v", name, a, b)
		}
	}
	equal("available", snap.Available, available)
	equal("cached", snap.Cached, cached)
	equal("buffers", snap.Buffers, buffers)
	equal("zswap", snap.Zswap, zswap)
	if strings.TrimSpace(snap.Ram.Mode) == "" {
		t.Fatal("ram mode is empty")
	}
}
