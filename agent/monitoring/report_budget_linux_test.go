//go:build linux

package monitoring

import "testing"

// G11's own gate, on the platform it was measured on: the three /proc text
// parsers are the ones that changed, and no other platform has them. Set at
// roughly three times the measured 142 so a runner with more interfaces, mounts
// and block devices still passes while a regression lands back over 300.
//
// Unlike TestGenerateReportAllocationBudget this counts the real sockets: Linux
// reads two totals from sockstat, at the same cost however many are open.
func TestGenerateReportAllocationBudgetLinux(t *testing.T) {
	if allocs := reportAllocations(t); allocs > 450 {
		t.Fatalf("GenerateReport allocates %.0f objects per report, budget is 450 (pre-G11 325, post-G11 142)", allocs)
	}
}
