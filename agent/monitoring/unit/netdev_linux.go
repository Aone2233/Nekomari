//go:build linux

package monitoring

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// procNetDevPath is a variable so a test can point the parser at a fixture. It
// is empty on platforms without procfs, where collectNetworkSample keeps using
// gopsutil (see netdev_other.go).
var procNetDevPath = "/proc/net/dev"

// procNetworkSample totals the selected interfaces straight from /proc/net/dev.
//
// gopsutil reads the same file and then builds one IOCountersStat per interface,
// each with a name string and twelve parsed numbers, for the two values this
// report carries. Measured on 2026-12-18 that cost 26.4 us / 13.6 KB / 48
// allocations per report against a floor of 16.9 us / 3 allocations for the
// read. The numbers are identical by construction: receive bytes is the first
// counter after the colon, transmit bytes the ninth.
func procNetworkSample(includeNics, excludeNics map[string]struct{}) (totalUp, totalDown uint64, names []string, err error) {
	err = withProcFile(procNetDevPath, func(data []byte) error {
		for len(data) > 0 {
			var line []byte
			line, data = nextLine(data)
			// The last colon, matching gopsutil: an aliased interface
			// ("eth0:1") carries a colon of its own.
			colon := bytes.LastIndexByte(line, ':')
			if colon <= 0 {
				// The two header lines carry no colon; anything else without a
				// colon is rejected below so a format change cannot be read as
				// "this interface has no traffic".
				if len(bytes.TrimSpace(line)) > 0 && !isProcNetDevHeader(line) {
					return fmt.Errorf("proc net dev: unreadable line %q", bytes.TrimSpace(line))
				}
				continue
			}
			name := bytes.TrimSpace(line[:colon])
			if len(name) == 0 {
				return errors.New("proc net dev: interface without a name")
			}
			rx, tx, ok := netDevCounters(line[colon+1:])
			if !ok {
				return fmt.Errorf("proc net dev: unreadable counters for %q", name)
			}
			if !shouldIncludeName(name, includeNics, excludeNics) {
				continue
			}
			names = append(names, string(name))
			totalUp += tx
			totalDown += rx
		}
		return nil
	})
	if err != nil {
		return 0, 0, nil, err
	}
	return totalUp, totalDown, names, nil
}

// isProcNetDevHeader reports whether line is one of the two header lines.
//
//	Inter-|   Receive                                                |  Transmit
//	 face |bytes    packets errs drop fifo frame compressed multicast|bytes ...
func isProcNetDevHeader(line []byte) bool {
	return bytes.IndexByte(line, '|') >= 0
}

// netDevCounters reads receive and transmit bytes out of the 16 counters that
// follow the interface name. A short or malformed line is rejected rather than
// partly read: a truncated counter is a traffic figure that looks plausible and
// is wrong.
func netDevCounters(fields []byte) (rx, tx uint64, ok bool) {
	tokens := newTokenScanner(fields)
	var values [9]uint64
	for i := range values {
		token, has := tokens.next()
		if !has {
			return 0, 0, false
		}
		value, _, parsed := parseUintBytes(token)
		if !parsed {
			return 0, 0, false
		}
		values[i] = value
	}
	return values[0], values[8], true
}

// shouldIncludeName is shouldInclude over the bytes of an interface name, so the
// per-interface string is only built for the interfaces the report carries.
func shouldIncludeName(name []byte, includeNics, excludeNics map[string]struct{}) bool {
	for pattern := range excludeNics {
		if nameMatchesPattern(pattern, name) {
			return false
		}
	}
	for pattern := range includeNics {
		if nameMatchesPattern(pattern, name) {
			return true
		}
	}
	for loopbackName := range loopbackNames {
		if hasBytePrefix(name, loopbackName) {
			return false
		}
	}
	return len(includeNics) == 0
}

// nameMatchesPattern is filepath.Match for the patterns an operator writes.
// Without meta characters Match is a plain comparison, so the fast path here is
// numerically identical; only a real glob pays for the string.
func nameMatchesPattern(pattern string, name []byte) bool {
	if strings.ContainsAny(pattern, "*?[\\") {
		matched, _ := filepath.Match(pattern, string(name))
		return matched
	}
	if len(pattern) != len(name) {
		return false
	}
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != name[i] {
			return false
		}
	}
	return true
}

func hasBytePrefix(name []byte, prefix string) bool {
	if len(name) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if name[i] != prefix[i] {
			return false
		}
	}
	return true
}
