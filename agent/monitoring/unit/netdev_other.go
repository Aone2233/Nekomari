//go:build !linux

package monitoring

import "errors"

// procNetDevPath is empty where procfs does not exist, so collectNetworkSample
// keeps using gopsutil exactly as it did before G11.
var procNetDevPath = ""

var errNoProcfs = errors.New("no procfs on this platform")

func procNetworkSample(includeNics, excludeNics map[string]struct{}) (totalUp, totalDown uint64, names []string, err error) {
	return 0, 0, nil, errNoProcfs
}
