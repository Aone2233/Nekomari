package monitoring

import "testing"

// G1: one report must not re-read the parts of /proc that cannot change between
// reports. Before the caches landed the median report cost 710.9 us, 243,566 B
// and 2,093 allocations on a 4 vCPU host; a single regression (the static CPU
// identity alone is 721 allocations) pushes the count back over this ceiling.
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
		t.Fatalf("GenerateReport allocates %.0f objects per report, budget is 1000 (pre-G1 baseline was 2078, post-G1 is 824)", allocs)
	}
}

func BenchmarkGenerateReport(b *testing.B) {
	GenerateReport()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		GenerateReport()
	}
}
