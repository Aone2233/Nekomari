package flags_pkg

import "fmt"

// Memory profiles for the Go runtime soft heap limit (the GOMEMLIMIT knob,
// applied with debug.SetMemoryLimit at startup).
//
// lean is the default and it changes two things, not one. A soft heap limit
// alone bounds what a runaway heap can reach, but the *steady state* of a small
// process is set by the GC target: with Go's default GOGC of 100 the collector
// lets the heap reach twice the live set, and an Agent whose live heap is 9 MiB
// therefore keeps about 9 MiB of dead objects resident between cycles. lean
// halves that headroom (GC target 30%) and puts the soft limit at 32 MiB, which
// is far above the working set and only bites if something starts leaking.
//
// Measured on this fork's reference host (Debian 13, 4 vCPU, 11 GiB) with three
// Agents running the same live 5-second report loop in parallel against one
// panel for 300 s, 28 RSS samples each: GOGC=100 with the 64 MiB ceiling
// reserved a median 24,788 KiB (peak 26,900), GOGC=50 25,400 KiB — no gain — and
// this profile 18,368 KiB (peak 20,456), i.e. 26% less resident per node. The
// CPU cost read from /proc/<pid>/stat over the same window is 67 vs 115 ticks,
// 0.24% to 0.41% of one core: about 6 seconds an hour for 6.4 MiB.
//
// GOGC=50 is in that table on purpose. It is the obvious middle setting and it
// did not buy anything here, which is why lean takes the target down to 30
// instead of splitting the difference.
//
// guard keeps the old behaviour for anyone who pinned it: a 64 MiB ceiling and
// Go's default GC target, so nothing about steady state moves and the limit only
// sharpens collection on runaway growth.
//
// small stays opt-in and trades CPU for resident memory: on the 1 vCPU test node
// the tight-loop harness moved from 12,024 to 11,332 KiB median RSS for roughly
// three times the collections and 2.4 times the pause time.
const (
	MemoryProfileLean  = "lean"
	MemoryProfileGuard = "guard"
	MemoryProfileSmall = "small"
	MemoryProfileOff   = "off"

	leanCeilingMiB  = 32
	guardCeilingMiB = 64
	smallCeilingMiB = 8

	// leanGCPercent is the GC target installed for lean. It is a percentage of
	// the live heap, so it costs nothing on a node whose heap is a few MiB.
	leanGCPercent = 30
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
	case "", MemoryProfileLean:
		return int64(leanCeilingMiB) << 20, "lean", nil
	case MemoryProfileGuard:
		return int64(guardCeilingMiB) << 20, "guard", nil
	case MemoryProfileSmall:
		return int64(smallCeilingMiB) << 20, "small", nil
	case MemoryProfileOff:
		return 0, "off", nil
	default:
		return 0, "", fmt.Errorf("invalid --memory-profile %q: expected lean, guard, small or off", profile)
	}
}

// MemoryGCPercent returns the GC target a profile asks for, or 0 when the
// profile leaves Go's default in place. It is separate from the ceiling because
// the two knobs answer different questions: the ceiling bounds a leak, the GC
// target sets how much dead heap is kept between collections.
func MemoryGCPercent(profile string) int {
	switch profile {
	case "", MemoryProfileLean:
		return leanGCPercent
	default:
		return 0
	}
}
