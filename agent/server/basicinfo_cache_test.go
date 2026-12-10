package server

import "testing"

func TestBasicIdentityIsMemoised(t *testing.T) {
	resetBasicIdentityCacheForTest()
	calls := map[string]int{}
	origGpu, origVirt, origKernel, origOS := basicInfoGpuName, basicInfoVirtualized, basicInfoKernel, basicInfoOS
	basicInfoGpuName = func() string { calls["gpu"]++; return "fixture-gpu" }
	basicInfoVirtualized = func() string { calls["virt"]++; return "fixture-virt" }
	basicInfoKernel = func() string { calls["kernel"]++; return "fixture-kernel" }
	basicInfoOS = func() string { calls["os"]++; return "fixture-os" }
	t.Cleanup(func() {
		basicInfoGpuName, basicInfoVirtualized, basicInfoKernel, basicInfoOS = origGpu, origVirt, origKernel, origOS
		resetBasicIdentityCacheForTest()
	})

	first := basicIdentityOf()
	second := basicIdentityOf()
	if first != second {
		t.Fatalf("identity changed between calls: %+v vs %+v", first, second)
	}
	if first.gpuName != "fixture-gpu" || first.virtualization != "fixture-virt" || first.kernel != "fixture-kernel" || first.os != "fixture-os" {
		t.Fatalf("unexpected identity: %+v", first)
	}
	for name, count := range calls {
		if count != 1 {
			t.Fatalf("%s read %d times, want 1 (memoised)", name, count)
		}
	}
	if len(calls) != 4 {
		t.Fatalf("expected all four sources to be consulted, got %v", calls)
	}
}
