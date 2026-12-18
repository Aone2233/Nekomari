package monitoring

import "testing"

// G1: one report must not re-read the parts of /proc that cannot change between
// reports. Before the caches landed the median report cost 710.9 us, 243,566 B
// and 2,093 allocations on a 4 vCPU host; a single regression (the static CPU
// identity alone is 721 allocations) pushes the count back over this ceiling.
//
// G11 then replaced the three per-report /proc text parsers with pooled reads
// and byte scanning, taking the report from 325 allocations / 56.6 KB / 214 us
// to 142 / 22.3 KB / ~160 us on the 2026-12-18 measurement host. The ceiling is
// set at 500 rather than at the measured 142 because the count carries the
// host's interface, mount and block-device counts, which a CI runner does not
// share with that host.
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
	if allocs > 500 {
		t.Fatalf("GenerateReport allocates %.0f objects per report, budget is 500 (pre-G1 baseline was 2078, post-G1 824, post-G11 142)", allocs)
	}
}

func BenchmarkGenerateReport(b *testing.B) {
	GenerateReport()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GenerateReport()
	}
}
