package cmd

import (
	"log"
	"math"
	"runtime/debug"

	pkg_flags "github.com/Aone2233/nekomari/agent/cmd/flags"
)

// setMemoryLimit is a seam: tests replace it to observe the requested limit
// without changing the process-wide runtime setting.
var setMemoryLimit = debug.SetMemoryLimit

// applyMemoryCeiling sets the Go runtime soft heap limit (the GOMEMLIMIT knob)
// from the profile, and logs the decision once at startup.
func applyMemoryCeiling(profile string, explicitMiB int) error {
	bytes, rule, err := pkg_flags.MemoryCeilingBytes(profile, explicitMiB)
	if err != nil {
		return err
	}
	if bytes == 0 {
		log.Printf("memory ceiling: disabled (rule %s)", rule)
		return nil
	}
	previous := setMemoryLimit(bytes)
	if previous == math.MaxInt64 {
		log.Printf("memory ceiling: %d MiB (rule %s, previous unlimited)", bytes>>20, rule)
		return nil
	}
	log.Printf("memory ceiling: %d MiB (rule %s, previous %d MiB)", bytes>>20, rule, previous>>20)
	return nil
}
