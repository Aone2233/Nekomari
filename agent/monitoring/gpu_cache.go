package monitoring

import (
	"sync"
	"time"

	unit "github.com/Aone2233/nekomari/agent/monitoring/unit"
)

// G2: with --enable-gpu every report ran "nvidia-smi -q -x" (through
// unit.GetDetailedGPUInfo) and, when that failed, ran it again through
// unit.GetDetailedGPUHost. At the 5 s interval the fleet uses, that is 17,280
// spawns a day on a GPU host for a number that is useful at 30 s. The poller is
// rate limited now: at most one attempt per gpuPollInterval, and the outcome --
// including a failure -- is served from the snapshot in between, so a broken
// nvidia-smi cannot spawn on every report either.
const gpuPollInterval = 30 * time.Second

var (
	gpuInfoSource = unit.GetDetailedGPUInfo
	gpuHostSource = unit.GetDetailedGPUHost
	gpuPollNow    = time.Now

	gpuCache struct {
		sync.Mutex
		infoAt  time.Time
		info    []unit.DetailedGPUInfo
		infoErr error
		hostAt  time.Time
		hosts   []string
		hostErr error
	}
)

func gpuPollDue(last time.Time, now time.Time) bool {
	return last.IsZero() || now.Sub(last) >= gpuPollInterval
}

func cachedDetailedGPUInfo() ([]unit.DetailedGPUInfo, error) {
	gpuCache.Lock()
	defer gpuCache.Unlock()
	now := gpuPollNow()
	if !gpuPollDue(gpuCache.infoAt, now) {
		return gpuCache.info, gpuCache.infoErr
	}
	gpuCache.info, gpuCache.infoErr = gpuInfoSource()
	gpuCache.infoAt = now
	return gpuCache.info, gpuCache.infoErr
}

func cachedDetailedGPUHost() ([]string, error) {
	gpuCache.Lock()
	defer gpuCache.Unlock()
	now := gpuPollNow()
	if !gpuPollDue(gpuCache.hostAt, now) {
		return gpuCache.hosts, gpuCache.hostErr
	}
	gpuCache.hosts, gpuCache.hostErr = gpuHostSource()
	gpuCache.hostAt = now
	return gpuCache.hosts, gpuCache.hostErr
}

func resetGPUProbeCacheForTest() {
	gpuCache.Lock()
	gpuCache.infoAt, gpuCache.info, gpuCache.infoErr = time.Time{}, nil, nil
	gpuCache.hostAt, gpuCache.hosts, gpuCache.hostErr = time.Time{}, nil, nil
	gpuCache.Unlock()
}
