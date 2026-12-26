package monitoring

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Aone2233/nekomari/agent/monitoring/netstatic"
	"github.com/shirou/gopsutil/v4/net"
)

func ConnectionsCount() (tcpCount, udpCount int, err error) {
	if runtime.GOOS == "linux" {
		return connectionsCountWithProcFallback(procRoot(), gopsutilConnectionsCount)
	}

	return gopsutilConnectionsCount()
}

func connectionsCountWithProcFallback(root string, fallback func() (int, int, error)) (tcpCount, udpCount int, err error) {
	var procErr error
	tcpCount, udpCount, procErr = procNetConnectionsCount(root)
	if procErr == nil {
		return tcpCount, udpCount, nil
	}

	tcpCount, udpCount, err = fallback()
	if err != nil && procErr != nil {
		return 0, 0, fmt.Errorf("proc net fast path failed: %w; gopsutil fallback failed: %w", procErr, err)
	}
	return tcpCount, udpCount, err
}

func gopsutilConnectionsCount() (tcpCount, udpCount int, err error) {
	tcps, err := net.Connections("tcp")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get TCP connections: %w", err)
	}
	udps, err := net.Connections("udp")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to get UDP connections: %w", err)
	}

	return len(tcps), len(udps), nil
}

func procRoot() string {
	if flags.HostProc != "" {
		return flags.HostProc
	}
	return "/proc"
}

func procNetConnectionsCount(root string) (tcpCount, udpCount int, err error) {
	// /proc/net/sockstat 只有一行 TCP: 和一行 UDP:，约 200 字节，
	// 而 countProcNetFiles 要整表解析 /proc/net/{tcp,tcp6,udp,udp6}，
	// 成本随主机连接数增长。sockstat 缺失/不可读/字段不全时再退回整表解析。
	if tcpCount, udpCount, sockErr := procNetSockstatCount(root); sockErr == nil {
		return tcpCount, udpCount, nil
	}

	tcpCount, err = countProcNetFiles(root, "tcp", "tcp6")
	if err != nil {
		return 0, 0, err
	}
	udpCount, err = countProcNetFiles(root, "udp", "udp6")
	if err != nil {
		return 0, 0, err
	}
	return tcpCount, udpCount, nil
}

// procNetSockstatCount 从 sockstat 读取 TCP/UDP 计数，语义与旧的整表解析一致：
// 数的是"所有 TCP socket，含 TIME_WAIT"，也就是 /proc/net/{tcp,tcp6} 的行数。
// sockstat 把这个数字拆成了 inuse 和 tw 两部分，所以要相加。
// sockstat 只统计 IPv4，IPv6 在 sockstat6 里，因此尽力补上 IPv6 的计数：
// 旧路径统计的是 tcp+tcp6 / udp+udp6，丢掉 IPv6 会是功能回退。
func procNetSockstatCount(root string) (tcpCount, udpCount int, err error) {
	tcpCount, udpCount, err = parseSockstatFile(filepath.Join(root, "net", "sockstat"), "TCP:", "UDP:")
	if err != nil {
		return 0, 0, err
	}

	if tcp6, udp6, err6 := parseSockstatFile(filepath.Join(root, "net", "sockstat6"), "TCP6:", "UDP6:"); err6 == nil {
		tcpCount += tcp6
		udpCount += udp6
	}
	return tcpCount, udpCount, nil
}

// parseSockstatFile 解析形如
//
//	TCP: inuse 118 orphan 0 tw 217 alloc 218 mem 216
//	UDP: inuse 3 mem 130
//
// 的计数行。TCP 行取 inuse + tw，UDP 行只取 inuse（UDP 没有 TIME_WAIT 语义）。
// 旧实现数的是 /proc/net/{tcp,tcp6} 的行数，即"所有 TCP socket，含 TIME_WAIT"，
// 而 sockstat 把这两部分分开报，只取 inuse 会漏掉 TIME_WAIT。
// tw 是可选字段：缺失时只少算 TIME_WAIT，不能因此判失败退回整表解析。
// 两行的 inuse 缺任意一个都算解析失败（由调用方决定是否回退）。
func parseSockstatFile(path, tcpKey, udpKey string) (tcpCount, udpCount int, err error) {
	var haveTCP, haveUDP bool
	err = withProcFile(path, func(data []byte) error {
		for len(data) > 0 {
			var line []byte
			line, data = nextLine(data)
			tokens := newTokenScanner(line)
			label, ok := tokens.next()
			if !ok {
				continue
			}
			isTCP := string(label) == tcpKey
			if !isTCP && string(label) != udpKey {
				continue
			}
			total := 0
			haveInuse := false
			for {
				field, ok := tokens.next()
				if !ok {
					break
				}
				if string(field) != "inuse" && (!isTCP || string(field) != "tw") {
					continue
				}
				raw, ok := tokens.next()
				if !ok {
					return fmt.Errorf("missing %s count in %s", field, path)
				}
				n, _, ok := parseUintBytes(raw)
				if !ok {
					return fmt.Errorf("malformed %s count %q in %s", field, raw, path)
				}
				if string(field) == "inuse" {
					haveInuse = true
				}
				total += int(n)
			}
			if !haveInuse {
				return fmt.Errorf("no inuse field in %s line of %s", label, path)
			}
			if isTCP {
				tcpCount, haveTCP = total, true
			} else {
				udpCount, haveUDP = total, true
			}
		}
		if !haveTCP || !haveUDP {
			return fmt.Errorf("no %s/%s inuse fields in %s", tcpKey, udpKey, path)
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return tcpCount, udpCount, nil
}

func countProcNetFiles(root string, names ...string) (int, error) {
	total := 0
	readAny := false
	for _, name := range names {
		count, err := countProcNetFile(filepath.Join(root, "net", name))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return 0, err
		}
		total += count
		readAny = true
	}
	if !readAny {
		return 0, fmt.Errorf("no proc net files found under %s", filepath.Join(root, "net"))
	}
	return total, nil
}

func countProcNetFile(path string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	count := 0
	scanner := bufio.NewScanner(file)
	header := true
	for scanner.Scan() {
		if header {
			header = false
			continue
		}
		if strings.TrimSpace(scanner.Text()) != "" {
			count++
		}
	}
	return count, scanner.Err()
}

var (
	// 预定义常见的回环和虚拟接口名称
	loopbackNames = map[string]struct{}{
		"br":      {},
		"cni":     {},
		"docker":  {},
		"podman":  {},
		"flannel": {},
		"lo":      {},
		"veth":    {}, // Docker
		"virbr":   {}, // KVM
		"vmbr":    {}, // Proxmox
		"tap":     {},
		"fwbr":    {},
		"fwpr":    {},
	}
)

// VnstatInterface represents a network interface in vnstat output
type VnstatInterface struct {
	Name    string        `json:"name"`
	Alias   string        `json:"alias"`
	Created VnstatDate    `json:"created"`
	Updated VnstatUpdated `json:"updated"`
	Traffic VnstatTraffic `json:"traffic"`
}

// VnstatDate represents date information
type VnstatDate struct {
	Date      VnstatDateInfo `json:"date"`
	Timestamp int64          `json:"timestamp"`
}

// VnstatUpdated represents updated information
type VnstatUpdated struct {
	Date      VnstatDateInfo `json:"date"`
	Time      VnstatTimeInfo `json:"time"`
	Timestamp int64          `json:"timestamp"`
}

// VnstatDateInfo represents date components
type VnstatDateInfo struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	Day   int `json:"day"`
}

// VnstatTimeInfo represents time components
type VnstatTimeInfo struct {
	Hour   int `json:"hour"`
	Minute int `json:"minute"`
}

// VnstatTraffic represents traffic data from vnstat
type VnstatTraffic struct {
	Total      VnstatTotal        `json:"total"`
	FiveMinute []VnstatTimeEntry  `json:"fiveminute"`
	Hour       []VnstatTimeEntry  `json:"hour"`
	Day        []VnstatTimeEntry  `json:"day"`
	Month      []VnstatMonthEntry `json:"month"`
	Year       []VnstatYearEntry  `json:"year"`
	Top        []VnstatTimeEntry  `json:"top"`
}

// VnstatTotal represents total traffic data
type VnstatTotal struct {
	Rx uint64 `json:"rx"`
	Tx uint64 `json:"tx"`
}

// VnstatTimeEntry represents a time-based traffic entry
type VnstatTimeEntry struct {
	ID        int            `json:"id"`
	Date      VnstatDateInfo `json:"date"`
	Time      VnstatTimeInfo `json:"time,omitempty"`
	Timestamp int64          `json:"timestamp"`
	Rx        uint64         `json:"rx"`
	Tx        uint64         `json:"tx"`
}

// VnstatMonthEntry represents a monthly traffic entry
type VnstatMonthEntry struct {
	ID        int            `json:"id"`
	Date      VnstatDateInfo `json:"date"`
	Timestamp int64          `json:"timestamp"`
	Rx        uint64         `json:"rx"`
	Tx        uint64         `json:"tx"`
}

// VnstatYearEntry represents a yearly traffic entry
type VnstatYearEntry struct {
	ID        int            `json:"id"`
	Date      VnstatDateInfo `json:"date"`
	Timestamp int64          `json:"timestamp"`
	Rx        uint64         `json:"rx"`
	Tx        uint64         `json:"tx"`
}

// VnstatOutput represents the complete vnstat JSON output
type VnstatOutput struct {
	VnstatVersion string            `json:"vnstatversion"`
	JsonVersion   string            `json:"jsonversion"`
	Interfaces    []VnstatInterface `json:"interfaces"`
}

// NetworkSpeed 返回两组流量数字，**语义互不相同，调用方必须按名字区分**：
//
//   - `kernelUp/kernelDown`：内核自开机以来的累计字节数。单调（除非主机或网卡重启），
//     是"取差值"这一操作的合法对象。
//   - `cycleUp/cycleDown`：自**计费周期重置日**以来的累计字节数（`--month-rotate`）。
//     它**不是**单调的：跨周期会归零，且历史实现里它还随账本保留期缩短而变小。
//
// ## 为什么必须分成两组
//
// 这两组数据原先共用一个字段（`Network.TotalUp/TotalDown` 按 `MonthRotate` 二选一），于是
// 下游把它当内核计数器做增量时，会拿"一种口径的基线"去减"另一种口径的当前值"。结果被判定为
// 计数器重置，`TrafficCounterDelta` 就把**整个累计值当成一次增量**记下来。
//
// 现场证据：CLISP（`--month-rotate 9`）在 06:12 与 09:58 各记录了一次 41 GB 的单点读数，而该
// 网卡自开机累计仅 0.29 GB、实测速率折算约 0.05 GB/天。那些 41 GB 是周期累计被整份当成增量。
//
// 分开之后：内核累计永远是合法的计数器（增量正确），周期累计永远是一个可以直接展示的累计值
// （不需要也不应该被求增量）。
func NetworkSpeed() (kernelUp, kernelDown, cycleUp, cycleDown, upSpeed, downSpeed uint64, err error) {
	includeNics := parseNics(flags.IncludeNics)
	excludeNics := parseNics(flags.ExcludeNics)

	// 内核累计与实时速率走同一条路径，两者的接口范围一致 —— 这一点是有意为之：
	// 只有两者口径相同，才能用"速率 × 时间"去独立校验累计值。
	kernelUp, kernelDown, upSpeed, downSpeed, err = getNetworkSpeedFallback(includeNics, excludeNics)
	if err != nil {
		return kernelUp, kernelDown, 0, 0, upSpeed, downSpeed, err
	}

	if flags.MonthRotate == 0 {
		// 不按周期统计时，周期累计没有意义，保持为零而不是重复内核累计 ——
		// 否则下游会看到两组相同的数字，从而无法发现"其中一组是错的"。
		return kernelUp, kernelDown, 0, 0, upSpeed, downSpeed, nil
	}

	cycle, err := currentCycleTraffic(includeNics, excludeNics)
	if err != nil {
		// 周期累计读不到时返回 0 并带上错误，**不回退到内核累计**。
		//
		// 回退是原先的行为，也正是错误数据的来源：一次回退就让调用方看到"周期累计突然变成
		// 0.29 GB"，与上一次的 41 GB 相比是断崖式下跌，下游据此判定计数器重置。宁可这一轮
		// 缺一个数（调用方会记录错误），也不要给出一个语义不同的数。
		return kernelUp, kernelDown, 0, 0, upSpeed, downSpeed,
			fmt.Errorf("cycle traffic unavailable: %w", err)
	}
	return kernelUp, kernelDown, cycle.Tx, cycle.Rx, upSpeed, downSpeed, nil
}

// currentCycleTraffic 汇总本周期内所有在范围内的网卡流量。
func currentCycleTraffic(includeNics, excludeNics map[string]struct{}) (netstatic.TrafficData, error) {
	if err := netstatic.StartOrContinue(); err != nil {
		return netstatic.TrafficData{}, err
	}
	perNic, _, err := netstatic.GetCycleTraffic()
	if err != nil {
		return netstatic.TrafficData{}, err
	}
	var total netstatic.TrafficData
	for name, entry := range perNic {
		if shouldInclude(name, includeNics, excludeNics) {
			total.Tx += entry.Tx
			total.Rx += entry.Rx
		}
	}
	return total, nil
}

func getNetworkSpeedFallback(includeNics, excludeNics map[string]struct{}) (totalUp, totalDown, upSpeed, downSpeed uint64, err error) {
	totalUp, totalDown, names, err := collectNetworkSample(includeNics, excludeNics)
	if err != nil {
		networkSpeedSample.Lock()
		networkSpeedSample.sampledAt = time.Time{}
		networkSpeedSample.rateValid = false
		networkSpeedSample.Unlock()
		return 0, 0, 0, 0, err
	}

	sort.Strings(names)
	scope := strings.Join(names, ",") + "|" + flags.IncludeNics + "|" + flags.ExcludeNics
	upSpeed, downSpeed = updateNetworkSpeedSampleWithScope(totalUp, totalDown, time.Now().UTC(), scope)
	return totalUp, totalDown, upSpeed, downSpeed, nil
}

func collectNetworkTotals(includeNics, excludeNics map[string]struct{}) (totalUp, totalDown uint64, err error) {
	totalUp, totalDown, _, err = collectNetworkSample(includeNics, excludeNics)
	return
}

func collectNetworkSample(includeNics, excludeNics map[string]struct{}) (totalUp, totalDown uint64, names []string, err error) {
	// G11: where procfs exists, read /proc/net/dev directly instead of letting
	// gopsutil build one IOCountersStat per interface for two numbers. A failure
	// here falls through to gopsutil, so an unreadable or unusual procfs keeps
	// reporting exactly what it reported before.
	if procNetDevPath != "" {
		if up, down, selected, fastErr := procNetworkSample(includeNics, excludeNics); fastErr == nil {
			if len(selected) == 0 {
				return 0, 0, nil, fmt.Errorf("no network interfaces selected")
			}
			return up, down, selected, nil
		}
	}

	ioCounters, err := net.IOCounters(true)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("failed to get network IO counters: %w", err)
	}

	if len(ioCounters) == 0 {
		return 0, 0, nil, fmt.Errorf("no network interfaces found")
	}

	for _, interfaceStats := range ioCounters {
		if shouldInclude(interfaceStats.Name, includeNics, excludeNics) {
			names = append(names, interfaceStats.Name)
			totalUp += interfaceStats.BytesSent
			totalDown += interfaceStats.BytesRecv
		}
	}

	if len(names) == 0 {
		return 0, 0, nil, fmt.Errorf("no network interfaces selected")
	}
	return totalUp, totalDown, names, nil
}

type networkSpeedState struct {
	sync.Mutex
	totalUp    uint64
	totalDown  uint64
	sampledAt  time.Time
	scope      string
	scopeID    string
	epoch      string
	rateValid  bool
	generation uint64
}

var networkSpeedSample networkSpeedState
var networkSampleSession = func() string {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("%x", nonce)
}()

// Metadata describes the same counter snapshot used for the reported rates.
func NetworkSampleMetadata() (sampledAt time.Time, epoch, scope string, rateValid bool) {
	networkSpeedSample.Lock()
	defer networkSpeedSample.Unlock()
	if !networkSpeedSample.sampledAt.IsZero() {
		scope = networkSpeedSample.scopeID
	}
	return networkSpeedSample.sampledAt, networkSpeedSample.epoch, scope, networkSpeedSample.rateValid
}

func updateNetworkSpeedSample(totalUp, totalDown uint64, now time.Time) (upSpeed, downSpeed uint64) {
	return updateNetworkSpeedSampleWithScope(totalUp, totalDown, now, "")
}

func updateNetworkSpeedSampleWithScope(totalUp, totalDown uint64, now time.Time, scope string) (upSpeed, downSpeed uint64) {
	networkSpeedSample.Lock()
	defer networkSpeedSample.Unlock()

	reset := networkSpeedSample.sampledAt.IsZero() || scope != networkSpeedSample.scope || totalUp < networkSpeedSample.totalUp || totalDown < networkSpeedSample.totalDown
	networkSpeedSample.rateValid = false
	if reset {
		networkSpeedSample.generation++
		hash := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d", networkSampleSession, scope, networkSpeedSample.generation)))
		// Sixteen hex characters: the epoch is compared for equality to decide
		// whether a traffic delta is admissible, never parsed, and the full digest
		// was 51 B of every report after compression.
		networkSpeedSample.epoch = fmt.Sprintf("%x", hash[:8])
		// 采集范围跨进程保持稳定，只在范围变化时更新指纹。
		if networkSpeedSample.scope != scope {
			networkSpeedSample.scope = scope
			networkSpeedSample.scopeID = ""
			if scope != "" {
				sum := sha256.Sum256([]byte(scope))
				networkSpeedSample.scopeID = fmt.Sprintf("%x", sum[:8])
			}
		}
		networkSpeedSample.totalUp = totalUp
		networkSpeedSample.totalDown = totalDown
		networkSpeedSample.sampledAt = now
		return 0, 0
	}

	elapsed := now.Sub(networkSpeedSample.sampledAt).Seconds()
	if elapsed <= 0 {
		return 0, 0
	}

	upDelta := safeCounterDelta(totalUp, networkSpeedSample.totalUp)
	downDelta := safeCounterDelta(totalDown, networkSpeedSample.totalDown)

	networkSpeedSample.totalUp = totalUp
	networkSpeedSample.totalDown = totalDown
	networkSpeedSample.sampledAt = now
	networkSpeedSample.rateValid = true

	return uint64(float64(upDelta) / elapsed), uint64(float64(downDelta) / elapsed)
}

func safeCounterDelta(current, previous uint64) uint64 {
	if current >= previous {
		return current - previous
	}
	return 0
}

func parseNics(nics string) map[string]struct{} {
	if nics == "" {
		return nil
	}
	nicSet := make(map[string]struct{})
	for _, nic := range strings.Split(nics, ",") {
		nicSet[strings.TrimSpace(nic)] = struct{}{}
	}
	return nicSet
}

func shouldInclude(nicName string, includeNics, excludeNics map[string]struct{}) bool {
	// 显式 exclude 永远优先：操作员明确说"不要这张卡"时，别的规则都不该把它加回来。
	for pattern := range excludeNics {
		if matched, _ := filepath.Match(pattern, nicName); matched {
			return false
		}
	}

	// 显式 include 优先于"默认排除虚拟网卡"。原先这里先按前缀排除再匹配 include，于是
	// --include-nics lo / br0 / veth* 永远选不中——而显式点名正是"我要监控这张网桥/容器
	// 网卡"的唯一表达方式。默认过滤只应约束没有被点名的网卡。
	for pattern := range includeNics {
		if matched, _ := filepath.Match(pattern, nicName); matched {
			return true
		}
	}

	// 没有被显式点名时，维持原有默认：回环与常见虚拟网卡前缀一律不统计。
	for loopbackName := range loopbackNames {
		if strings.HasPrefix(nicName, loopbackName) {
			return false
		}
	}

	return len(includeNics) == 0 // 如果没有定义白名单，则默认包含所有非回环接口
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

func InterfaceList() ([]string, error) {
	includeNics := parseNics(flags.IncludeNics)
	excludeNics := parseNics(flags.ExcludeNics)
	interfaces := []string{}

	ioCounters, err := net.IOCounters(true)
	if err != nil {
		return nil, err
	}
	for _, interfaceStats := range ioCounters {
		if shouldInclude(interfaceStats.Name, includeNics, excludeNics) {
			interfaces = append(interfaces, interfaceStats.Name)
		}
	}
	return interfaces, nil
}
