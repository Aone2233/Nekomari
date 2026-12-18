//go:build linux

package monitoring

// The /proc/net/dev fast path only exists on Linux: on the other platforms
// collectNetworkSample keeps using gopsutil, and gopsutil does not read
// HOST_PROC there, so an exact comparison is not possible and this file is not
// compiled.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	gnet "github.com/shirou/gopsutil/v4/net"
)

// TestProcNetworkSampleMatchesGopsutil compares against the library the report
// used before G11, on a fixed file: gopsutil honours HOST_PROC, so both sides
// read the same bytes and the comparison can be exact. A live comparison would
// race with the host's own traffic — an early version of this test failed by
// 56 bytes for exactly that reason.
func TestProcNetworkSampleMatchesGopsutil(t *testing.T) {
	const body = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1111 1 0 0 0 0 0 0 2222 1 0 0 0 0 0 0
  eth0: 3333 2 0 0 0 0 0 0 4444 2 0 0 0 0 0 0
docker0: 5555 3 0 0 0 0 0 0 6666 3 0 0 0 0 0 0
br-abc: 7777 4 0 0 0 0 0 0 8888 4 0 0 0 0 0 0
eth0:1: 9999 5 0 0 0 0 0 0 1010 5 0 0 0 0 0 0
`
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "net"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "net", "dev")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOST_PROC", dir)
	old := procNetDevPath
	procNetDevPath = path
	t.Cleanup(func() { procNetDevPath = old })

	sets := []map[string]struct{}{
		nil,
		{"lo": {}},
		{"docker0": {}},
		{"*0": {}},
		{"eth0": {}},
	}
	for _, include := range sets {
		for _, exclude := range sets {
			wantUp, wantDown, wantNames := gopsutilSample(t, include, exclude)
			up, down, names, err := procNetworkSample(include, exclude)
			if err != nil {
				t.Fatalf("procNetworkSample(include=%v, exclude=%v): %v", include, exclude, err)
			}
			if up != wantUp || down != wantDown {
				t.Fatalf("include=%v exclude=%v: up/down = %d/%d, gopsutil said %d/%d", include, exclude, up, down, wantUp, wantDown)
			}
			sort.Strings(names)
			if got := strings.Join(names, ","); got != wantNames {
				t.Fatalf("include=%v exclude=%v: names = %v, gopsutil said %s", include, exclude, names, wantNames)
			}
		}
	}
}

// TestProcNetworkSampleMatchesGopsutilLive is the live half: the numbers must
// agree with the library on the real file too, within the traffic that flows
// between the two reads.
func TestProcNetworkSampleMatchesGopsutilLive(t *testing.T) {
	if procNetDevPath == "" {
		t.Skip("no procfs")
	}
	if _, err := os.Stat(procNetDevPath); err != nil {
		t.Skipf("no %s: %v", procNetDevPath, err)
	}
	wantUp, wantDown, wantNames := gopsutilSample(t, nil, nil)
	up, down, names, err := procNetworkSample(nil, nil)
	if err != nil {
		t.Fatalf("procNetworkSample: %v", err)
	}
	sort.Strings(names)
	if got := strings.Join(names, ","); got != wantNames {
		t.Fatalf("names = %s, gopsutil said %s", got, wantNames)
	}
	tolerance := uint64(1 << 20)
	if diff := absDiff(up, wantUp); diff > tolerance {
		t.Fatalf("up = %d, gopsutil said %d (diff %d)", up, wantUp, diff)
	}
	if diff := absDiff(down, wantDown); diff > tolerance {
		t.Fatalf("down = %d, gopsutil said %d (diff %d)", down, wantDown, diff)
	}
}

func absDiff(a, b uint64) uint64 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestProcNetworkSampleRejectsTruncatedCounters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dev")
	body := "Inter-|   Receive                                                |  Transmit\n" +
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
		"  eth0: 1 2 3\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	old := procNetDevPath
	procNetDevPath = path
	t.Cleanup(func() { procNetDevPath = old })

	if _, _, _, err := procNetworkSample(nil, nil); err == nil {
		t.Fatal("a truncated counter line must be rejected, not partly read")
	}
}

func TestCollectNetworkSampleAllocationBudget(t *testing.T) {
	if procNetDevPath == "" {
		t.Skip("no procfs")
	}
	include := parseNics("")
	exclude := parseNics("lo,docker0")
	collectNetworkSample(include, exclude)
	allocs := testing.AllocsPerRun(20, func() { collectNetworkSample(include, exclude) })
	// gopsutil allocated 48 objects for the same numbers (one struct and one
	// name per interface); the direct parser allocates the selected names, the
	// slice and the sort.
	if allocs > 12 {
		t.Fatalf("collectNetworkSample allocates %.0f objects, budget is 12 (pre-G11 was 48)", allocs)
	}
}

func BenchmarkG11NetworkSample(b *testing.B) {
	include := parseNics("")
	exclude := parseNics("lo,docker0")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, _, err := collectNetworkSample(include, exclude); err != nil {
			b.Fatal(err)
		}
	}
}

// gopsutilSample is the reference: the same numbers the report read before G11.
func gopsutilSample(t *testing.T, include, exclude map[string]struct{}) (up, down uint64, names string) {
	t.Helper()
	counters, err := gnet.IOCounters(true)
	if err != nil {
		t.Fatalf("gopsutil: %v", err)
	}
	var selected []string
	for _, c := range counters {
		if shouldInclude(c.Name, include, exclude) {
			selected = append(selected, c.Name)
			up += c.BytesSent
			down += c.BytesRecv
		}
	}
	sort.Strings(selected)
	return up, down, strings.Join(selected, ",")
}
