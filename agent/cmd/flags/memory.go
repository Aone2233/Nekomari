package flags_pkg

import "fmt"

// Memory profiles for the Go runtime soft heap limit (the GOMEMLIMIT knob,
// applied with debug.SetMemoryLimit at startup).
//
// guard is the default: the limit sits well above the working set of a normal
// Agent -- the harness measured 11-16 MiB RSS with heap_sys around 12 MiB on a
// 1 vCPU node -- so steady-state behaviour is unchanged and the limit only
// sharpens collection if the heap starts growing without bound.
//
// small is opt-in and trades CPU for resident memory: on the 1 vCPU test node
// the tight-loop harness moved from 12,024 to 11,332 KiB median RSS for roughly
// three times the collections and 2.4 times the pause time. It exists for 1 GB
// nodes that would rather spend CPU than memory.
const (
	MemoryProfileGuard = "guard"
	MemoryProfileSmall = "small"
	MemoryProfileOff   = "off"

	guardCeilingMiB = 64
	smallCeilingMiB = 8
)

// MemoryCeilingBytes resolves the soft heap limit in bytes. An explicit ceiling
// wins over the profile, and zero means no limit. The second value names the
// rule that produced the number, for the startup log and for tests.
func MemoryCeilingBytes(profile string, explicitMiB int) (int64, string, error) {
	if explicitMiB < 0 {
		return 0, "", fmt.Errorf("invalid --memory-ceiling-mib %d: cannot be negative", explicitMiB)
	}
	if explicitMiB > 0 {
		return int64(explicitMiB) << 20, "explicit", nil
	}
	switch profile {
	case "", MemoryProfileGuard:
		return int64(guardCeilingMiB) << 20, "guard", nil
	case MemoryProfileSmall:
		return int64(smallCeilingMiB) << 20, "small", nil
	case MemoryProfileOff:
		return 0, "off", nil
	default:
		return 0, "", fmt.Errorf("invalid --memory-profile %q: expected guard, small or off", profile)
	}
}
