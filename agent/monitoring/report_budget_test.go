package monitoring

import "testing"

// G1: one report must not re-read the parts of /proc that cannot change between
// reports. Before the caches landed the median report cost 710.9 us, 243,566 B
// and 2,093 allocations on a 4 vCPU host; a single regression (the static CPU
// identity alone is 721 allocations) pushes the count back over this ceiling.
//
// G11 then replaced the three per-report /proc text parsers with pooled reads
// and byte scanning, taking the report from 325 allocations / 56.6 KB / 214 us
// to 142 / 22.3 KB / ~160 us on the 2026-12-18 measurement host. The tight
// ceiling that follows from that measurement lives in report_budget_linux_test.go
// and applies to Linux only: the Windows and macOS report paths reach their
// numbers through gopsutil and the platform APIs, which were never measured, so
// this file keeps the ceiling they have always passed. That is not theoretical:
// when this ceiling was lowered to 500 for everyone, the Windows runner measured
// 755 (windows-latest, 2026-12-18) while Linux measured 142.
func TestGenerateReportAllocationBudget(t *testing.T) {
	// Pin the readers that would otherwise measure a different code path, and
	// restore whatever another test in this package left behind.
	saved := flags
	flags.MemoryIncludeCache = false
	flags.MemoryReportRawUsed = false
	flags.IncludeMountpoints = ""
	t.Cleanup(func() { flags = saved })

	// Warm the caches: only the steady state is under budget.
	for i := 0; i < 3; i++ {
		GenerateReport()
	}
	allocs := testing.AllocsPerRun(10, func() { GenerateReport() })
	if allocs > 1000 {
		t.Fatalf("GenerateReport allocates %.0f objects per report, budget is 1000 (pre-G1 baseline was 2078, post-G1 824, post-G11 142 on Linux)", allocs)
	}
}

func BenchmarkGenerateReport(b *testing.B) {
	GenerateReport()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GenerateReport()
	}
}
