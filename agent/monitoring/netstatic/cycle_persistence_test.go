package netstatic

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 这一组用例钉住"重启之后本周期累计仍然连续"这件事的两半：
//
//  1. 周期累计与增量基线不再跟全量账本共用一个文件，所以进程被 SIGKILL（硬断电、OOM、
//     没走 Stop 的容器重启）时最多丢一个 SaveInterval，而不是一个 DefaultRewriteInterval；
//  2. 空档之后的那个增量只从**日桶**里丢掉，仍然计入**周期累计** —— 只要主机没有重启。

func TestCycleStateSurvivesASigkillThatBeatsTheLedgerRewrite(t *testing.T) {
	resetState(t)
	SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	oldRewrite := DefaultRewriteInterval
	DefaultRewriteInterval = 1800
	t.Cleanup(func() { DefaultRewriteInterval = oldRewrite })

	now := uint64(time.Now().Unix())
	resetDay := cycleResetDay(9, time.Now())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{
		"eth0": {Tx: 7 << 30, Rx: 8 << 30, ResetDay: resetDay, StartedAt: now - 3600},
	}
	lastCounters["eth0"] = CounterSample{Tx: 100, Rx: 200, At: now - 1800}
	if err := saveToFileLocked(); err != nil {
		mu.Unlock()
		t.Fatalf("save: %v", err)
	}

	// 十分钟后的保存 tick：累计器又长了一段，但全量账本仍在限流窗口内，不许重写 ——
	// 被判死的那一刻，磁盘上就只剩这个小文件是新的。
	store.Cycles["eth0"] = CycleTraffic{Tx: 9 << 30, Rx: 10 << 30, ResetDay: resetDay, StartedAt: now - 3600}
	lastCounters["eth0"] = CounterSample{Tx: 500, Rx: 600, At: now}
	if shouldRewriteFileLocked(now + 600) {
		mu.Unlock()
		t.Fatal("the full ledger must still be throttled here, or this test proves nothing")
	}
	persistCycleStateLocked()
	mu.Unlock()

	// SIGKILL：内存全没了，只剩下磁盘。主账本里那份是十分钟前的旧值。
	mu.Lock()
	lastCounters = map[string]CounterSample{}
	store = NetStatic{Interfaces: map[string][]TrafficData{}}
	mu.Unlock()
	if err := loadFromFileLocked(); err != nil {
		t.Fatalf("load: %v", err)
	}

	mu.RLock()
	defer mu.RUnlock()
	if got := store.Cycles["eth0"].Tx; got != 9<<30 {
		t.Errorf("cycle total after the kill = %d, want %d: the ten minutes the ledger's rewrite throttle "+
			"had not written yet are what the panel shows as this cycle's usage", got, uint64(9<<30))
	}
	if got := lastCounters["eth0"].At; got != now {
		t.Errorf("baseline timestamp = %d, want %d: a stale baseline makes the next interval span the gap "+
			"and be rejected", got, now)
	}
}

// 主账本读不出来时，周期累计不能跟着归零：它是另一份文件，而且它才是操作员对照服务商账单看的
// 那个数字。原先的路径只把坏文件改名成 .bak 就从零开始，而且不写一行日志。
func TestACorruptSampleLedgerKeepsTheCycleTotal(t *testing.T) {
	resetState(t)
	dir := t.TempDir()
	SaveFilePath = filepath.Join(dir, "net_static.json")

	now := uint64(time.Now().Unix())
	resetDay := cycleResetDay(9, time.Now())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{
		"eth0": {Tx: 5 << 30, Rx: 6 << 30, ResetDay: resetDay, StartedAt: now - 600},
	}
	lastCounters["eth0"] = CounterSample{Tx: 1 << 20, Rx: 2 << 20, At: now}
	persistCycleStateLocked()
	mu.Unlock()

	// 一次被截断的写入：这是旧的（非原子）路径留下的形状，也是一块坏盘留下的形状。
	if err := os.WriteFile(SaveFilePath, []byte("{\"interfaces\":{\"eth0\":[{\"timestamp\":"), 0o644); err != nil {
		t.Fatalf("write the corrupt ledger: %v", err)
	}

	mu.Lock()
	store = NetStatic{Interfaces: map[string][]TrafficData{}}
	lastCounters = map[string]CounterSample{}
	mu.Unlock()

	if err := loadFromFileLocked(); err != nil {
		t.Fatalf("a corrupt ledger must not block start: %v", err)
	}

	mu.RLock()
	tx := store.Cycles["eth0"].Tx
	baseline, ok := lastCounters["eth0"]
	mu.RUnlock()
	if tx != 5<<30 {
		t.Errorf("cycle total = %d after a corrupt sample ledger, want %d: the cycle ledger is a separate "+
			"file and is the copy that survived", tx, uint64(5<<30))
	}
	if !ok || baseline.At != now {
		t.Errorf("baseline = %+v, want the one from the cycle ledger", baseline)
	}
	if _, err := os.Stat(SaveFilePath + ".bak"); err != nil {
		t.Errorf("the unreadable ledger must be kept beside the new one: %v", err)
	}
}

// 空档之后的增量：日桶不收，周期累计收。
//
// 这是"重启后本周期累计仍按上一重置周期算"的关键一环。没有它，进程被 SIGKILL 之后恢复的那个
// 增量会因为"距上次采集太久"被整段丢掉，面板的周期累计比服务商账单少一截，而且少的那一截没有
// 任何痕迹。
func TestAGapDeltaIsCountedToTheCycleWhenTheHostDidNotReboot(t *testing.T) {
	resetState(t)
	pinLinkSpeed(t, 10000, nil)
	now := uint64(time.Now().Unix())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{}
	const gap = 20 * time.Minute // 长于 deltaGapLimit()
	prev := CounterSample{Tx: 1 << 30, Rx: 1 << 30, At: now - uint64(gap.Seconds())}
	lastCounters["eth0"] = prev
	// 主机在基线之前就开着：这段时间的计数器差值全部是真实搬运的字节。
	bootTime = func() (uint64, error) { return prev.At - 86400, nil }
	mu.Unlock()

	// 6 GiB / 20 分钟 ≈ 402 Mbps，在 10 Gbps 链路上完全可能。
	const grew = uint64(6 << 30)
	sampleInterfaceLocked("eth0", prev.Tx+grew, prev.Rx+grew, now, now)

	mu.Lock()
	defer mu.Unlock()
	if got := store.Cycles["eth0"].Tx; got != grew {
		t.Errorf("cycle total = %d, want %d: a gap delta that the day buckets must refuse still belongs to "+
			"the billing cycle, and dropping it is what makes the panel under-report after a restart", got, grew)
	}
	if n := len(staticCache["eth0"]); n != 0 {
		t.Errorf("the gap delta became %d day bucket(s); it has no day to belong to", n)
	}
	if got := lastCounters["eth0"].At; got != now {
		t.Errorf("baseline = %d, want %d: the next interval must be measured from this reading", got, now)
	}
}

// 反过来：空档里主机重启过，抵消的差值只是两个不同计数的差，收下它就是把一次重启记成流量。
func TestAGapDeltaIsNotCountedWhenTheHostRebootedInTheGap(t *testing.T) {
	resetState(t)
	pinLinkSpeed(t, 10000, nil)
	now := uint64(time.Now().Unix())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{}
	const gap = 20 * time.Minute
	prev := CounterSample{Tx: 1 << 30, Rx: 1 << 30, At: now - uint64(gap.Seconds())}
	lastCounters["eth0"] = prev
	bootTime = func() (uint64, error) { return prev.At + 600, nil }
	mu.Unlock()

	const grew = uint64(6 << 30)
	sampleInterfaceLocked("eth0", prev.Tx+grew, prev.Rx+grew, now, now)

	mu.Lock()
	defer mu.Unlock()
	if got := store.Cycles["eth0"].Tx; got != 0 {
		t.Errorf("cycle total = %d, want 0: the counters from before the boot and after it are not one "+
			"interval's traffic", got)
	}
}

// 读不到开机时刻时，宁可少记也不猜：这条判据没有替代品。
func TestAGapDeltaIsNotCountedWhenTheBootTimeIsUnknown(t *testing.T) {
	resetState(t)
	now := uint64(time.Now().Unix())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{}
	const gap = 20 * time.Minute
	prev := CounterSample{Tx: 1 << 30, Rx: 1 << 30, At: now - uint64(gap.Seconds())}
	lastCounters["eth0"] = prev
	bootTime = func() (uint64, error) { return 0, errors.New("no btime on this host") }
	mu.Unlock()

	sampleInterfaceLocked("eth0", prev.Tx+(6<<30), prev.Rx+(6<<30), now, now)

	mu.Lock()
	defer mu.Unlock()
	if got := store.Cycles["eth0"].Tx; got != 0 {
		t.Errorf("cycle total = %d with no usable boot time, want 0", got)
	}
	ok, why := gapAttributable("eth0", prev, 6<<30, 6<<30, gap)
	if ok || why == "" {
		t.Fatalf("gapAttributable = (%v, %q); a refusal must say why, the log is its only trace", ok, why)
	}
}

// 空档里那个差值超过链路物理上限时也不是时间归属问题，而是数值不可信，两条账本都不收。
func TestAGapDeltaBeyondTheLinkRateIsNotCountedAnywhere(t *testing.T) {
	resetState(t)
	pinLinkSpeed(t, 1000, nil) // 1 Gbps：20 分钟最多约 150 GB
	now := uint64(time.Now().Unix())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{}
	const gap = 20 * time.Minute
	prev := CounterSample{Tx: 1 << 30, Rx: 1 << 30, At: now - uint64(gap.Seconds())}
	lastCounters["eth0"] = prev
	bootTime = func() (uint64, error) { return prev.At - 86400, nil }
	mu.Unlock()

	const absurd = uint64(400 << 30) // 400 GiB
	sampleInterfaceLocked("eth0", prev.Tx+absurd, prev.Rx+absurd, now, now)

	mu.Lock()
	defer mu.Unlock()
	if got := store.Cycles["eth0"].Tx; got != 0 {
		t.Errorf("cycle total = %d, want 0: 400 GiB in 20 minutes is not traffic a 1 Gbps link carried", got)
	}
	if n := len(staticCache["eth0"]); n != 0 {
		t.Errorf("the implausible delta became %d day bucket(s)", n)
	}
}

// 正常的一个采集间隔仍然同时进日桶与周期累计：这条路径不能因为上面那条分支而移位。
func TestANormalIntervalStillFeedsBothLedgers(t *testing.T) {
	resetState(t)
	pinLinkSpeed(t, 1000, nil)
	now := uint64(time.Now().Unix())

	mu.Lock()
	config = configOrDefault(NetStaticConfig{DataPreserveDay: 31, MonthRotate: 9})
	store.Config = config
	store.Cycles = map[string]CycleTraffic{}
	lastCounters["eth0"] = CounterSample{Tx: 1000, Rx: 1000, At: now - 30}
	mu.Unlock()

	sampleInterfaceLocked("eth0", 1000+1<<20, 1000+2<<20, now, now)

	mu.Lock()
	defer mu.Unlock()
	if n := len(staticCache["eth0"]); n != 1 {
		t.Fatalf("day buckets = %d, want 1", n)
	}
	if got := store.Cycles["eth0"].Tx; got != 1<<20 {
		t.Errorf("cycle total = %d, want %d", got, uint64(1<<20))
	}
	if got := store.Cycles["eth0"].Rx; got != 2<<20 {
		t.Errorf("cycle down = %d, want %d", got, uint64(2<<20))
	}
}

// 保存 tick 必须真的把小账本写出去 —— 上面那些用例直接调 persistCycleStateLocked，钉住的是
// 内容；这条钉住的是"它挂在 tick 上"这件事，缺了它就等于文件永远不写。
func TestTheSaveTickWritesTheSmallLedger(t *testing.T) {
	resetState(t)
	SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	t.Cleanup(func() {
		if err := Stop(); err != nil {
			t.Error(err)
		}
	})

	if err := SetNewConfig(NetStaticConfig{
		DetectInterval: 0.05,
		SaveInterval:   0.2,
		Nics:           []string{"eth0-does-not-exist"},
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	// SetNewConfig 会顺手写一次，所以先删掉：这条用例要证明的是 tick 在写，不是配置在写。
	if err := os.Remove(cycleStatePath()); err != nil {
		t.Fatalf("remove the file written by the configuration: %v", err)
	}
	if err := StartOrContinue(); err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(cycleStatePath()); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s was never written: the cycle total only reaches disk on the throttled full rewrite, "+
		"so a SIGKILL loses up to %s of it", cycleStatePath(), time.Duration(DefaultRewriteInterval)*time.Second)
}
