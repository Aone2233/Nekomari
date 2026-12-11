package monitoring

import (
	"fmt"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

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
	diskUsageFn = func(string) (*disk.UsageStat, error) {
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

// A mount table that changes must be re-parsed: the test above proves the
// reuse, this proves the reuse is not permanent.
func TestDiskReparsesWhenTheMountTableChanges(t *testing.T) {
	resetDiskPartitionCacheForTest()
	origParts, origStamp, origUsage := diskPartitionsFn, mountTableStampFn, diskUsageFn
	t.Cleanup(func() {
		diskPartitionsFn, mountTableStampFn, diskUsageFn = origParts, origStamp, origUsage
		resetDiskPartitionCacheForTest()
	})
	stamp := "before"
	inner := func(bool) ([]disk.PartitionStat, error) {
		return []disk.PartitionStat{{Device: "/dev/sda", Mountpoint: "/mnt/a", Fstype: "ext4"}}, nil
	}
	parseCalls := 0
	diskPartitionsFn = func(all bool) ([]disk.PartitionStat, error) {
		parseCalls++
		return inner(all)
	}
	mountTableStampFn = func() string { return stamp }
	diskUsageFn = func(string) (*disk.UsageStat, error) {
		return &disk.UsageStat{Total: 1 << 40, Used: 1 << 30, Fstype: "ext4"}, nil
	}

	_ = Disk()
	stamp = "after"
	_ = Disk()
	if parseCalls != 2 {
		t.Fatalf("mount table parsed %d times across a table change, want 2", parseCalls)
	}
}
