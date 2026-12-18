//go:build linux

package monitoring

import "testing"

// G11's own gate, on the platform it was measured on: the three /proc text
// parsers are the ones that changed, and no other platform has them. Set at
// roughly three times the measured 142 so a runner with more interfaces, mounts
// and block devices still passes while a regression lands back over 300.
func TestGenerateReportAllocationBudgetLinux(t *testing.T) {
	saved := flags
	flags.MemoryIncludeCache = false
	flags.MemoryReportRawUsed = false
	flags.IncludeMountpoints = ""
	t.Cleanup(func() { flags = saved })

	for i := 0; i < 3; i++ {
		GenerateReport()
	}
	allocs := testing.AllocsPerRun(10, func() { GenerateReport() })
	if allocs > 450 {
		t.Fatalf("GenerateReport allocates %.0f objects per report, budget is 450 (pre-G11 325, post-G11 142)", allocs)
	}
}
