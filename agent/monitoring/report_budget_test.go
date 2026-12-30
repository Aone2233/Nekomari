package monitoring

import (
	"runtime"
	"testing"
)

// reportAllocationBudget is the most one report may allocate, sockets aside.
//
// Linux allocates 120 to 145. Windows allocates 172 with two drives and two
// network interfaces; another drive adds up to 43, another interface up to 8. So
// 450 also fits bigger machines, and on Linux it is far below the 830 of a report
// that reads the static CPU identity again. Windows needs only about 50 for that,
// too little to show here, but the caller is shared code, so the Linux run catches
// it for both. macOS and FreeBSD were never measured and keep the old ceiling.
func reportAllocationBudget() float64 {
	switch runtime.GOOS {
	case "linux", "windows":
		return 450
	default:
		return 1000
	}
}

// reportAllocations is what one report allocates once the caches are warm.
func reportAllocations(t *testing.T) float64 {
	t.Helper()
	// Pin the readers that would otherwise measure a different code path. Every
	// test of the package shares this configuration, so put it back afterwards.
	saved := *flags
	t.Cleanup(func() { *flags = saved })
	flags.MemoryIncludeCache = false
	flags.MemoryReportRawUsed = false
	flags.IncludeMountpoints = ""

	for i := 0; i < 3; i++ {
		GenerateReport()
	}
	return testing.AllocsPerRun(10, func() { GenerateReport() })
}

// G1: one report must not re-read the parts of /proc that cannot change between
// reports. Before the caches landed the median report cost 710.9 us, 243,566 B
// and 2,093 allocations on a 4 vCPU host; a single regression (the static CPU
// identity alone is 721 allocations) pushes the count back over this ceiling.
//
// The socket count is a fixed answer here, because off Linux it decided the
// result. gopsutil formats the addresses of every socket on the machine just to
// count them: two allocations per TCP socket, one per UDP socket. On 2026-12-30
// windows-latest measured the same agent at anything from 1001 to 1274, against a
// ceiling of 1000, depending on how many connections the job had open.
func TestGenerateReportAllocationBudget(t *testing.T) {
	counted := connectionsSource
	t.Cleanup(func() { connectionsSource = counted })
	asked := false
	connectionsSource = func() (tcp, udp int, err error) {
		asked = true
		return 120, 30, nil
	}

	allocs := reportAllocations(t)
	if !asked {
		t.Fatal("the report no longer counts sockets through connectionsSource, so this budget depends on the machine again")
	}
	if budget := reportAllocationBudget(); allocs > budget {
		t.Fatalf("GenerateReport allocates %.0f objects per report, budget is %.0f (pre-G1 baseline was 2078, post-G1 824; post-G11 142 on Linux, 172 on Windows)", allocs, budget)
	}
}

func BenchmarkGenerateReport(b *testing.B) {
	GenerateReport()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GenerateReport()
	}
}
