package cmd

import (
	"log"
	"math"
	"os"
	"runtime/debug"
	"strings"

	pkg_flags "github.com/Aone2233/nekomari/agent/cmd/flags"
)

// setMemoryLimit is a seam: tests replace it to observe the requested limit
// without changing the process-wide runtime setting.
var setMemoryLimit = debug.SetMemoryLimit

// setGCPercent is the same kind of seam for the GC target.
var setGCPercent = debug.SetGCPercent

// goGCEnvKey is Go's own variable for the GC target. When it is set the
// operator has made the decision already, exactly as with GOMEMLIMIT.
const goGCEnvKey = "GOGC"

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
	} else {
		log.Printf("memory ceiling: %d MiB (rule %s, previous %d MiB)", bytes>>20, rule, previous>>20)
	}
	applyGCPercent(profile)
	return nil
}

// applyGCPercent installs the profile's GC target unless the operator set GOGC.
// A ceiling on its own does not bound steady state: it caps how far a runaway
// heap can grow, while the GC target decides how much dead heap is kept between
// collections, which is where a small Agent's resident memory actually goes.
func applyGCPercent(profile string) {
	if strings.TrimSpace(os.Getenv(goGCEnvKey)) != "" {
		log.Printf("GC target: %s is set (%q); leaving it alone", goGCEnvKey, strings.TrimSpace(os.Getenv(goGCEnvKey)))
		return
	}
	percent := pkg_flags.MemoryGCPercent(profile)
	if percent <= 0 {
		return
	}
	previous := setGCPercent(percent)
	log.Printf("GC target: %d%% (previous %d%%)", percent, previous)
}
