package monitoring

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/agent/monitoring/netstatic"
)

// writeFakeProcFile 在伪造的 proc root 下写一个 <root>/net/<name> 文件
func writeFakeProcFile(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, "net")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("failed to create fake proc net dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write fake %s: %v", name, err)
	}
}

// procNetTable 生成一个带表头、共 rows 行数据的 /proc/net/{tcp,udp} 样式文件
func procNetTable(rows int) string {
	var b strings.Builder
	b.WriteString("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n")
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&b, "%4d: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000 1000 0 %d 1 0000000000000000 100 0 0 10 0\n", i, i)
	}
	return b.String()
}

// 下列 sockstat/sockstat6 内容逐字来自 OC424 的 /proc/net/sockstat（与 sockstat6）
const (
	liveSockstat  = "sockets: used 428\nTCP: inuse 118 orphan 0 tw 217 alloc 218 mem 216\nUDP: inuse 3 mem 130\nUDPLITE: inuse 0\nRAW: inuse 0\nFRAG: inuse 0 memory 0\n"
	liveSockstat6 = "TCP6: inuse 5\nUDP6: inuse 6\nUDPLITE6: inuse 0\nRAW6: inuse 1\nFRAG6: inuse 0 memory 0\n"
)

func TestProcNetConnectionsCountPrefersSockstat(t *testing.T) {
	root := t.TempDir()
	writeFakeProcFile(t, root, "sockstat", liveSockstat)
	writeFakeProcFile(t, root, "sockstat6", liveSockstat6)
	// 同时放上整表：sockstat 可用时不应该再去解析它们
	writeFakeProcFile(t, root, "tcp", procNetTable(50))
	writeFakeProcFile(t, root, "tcp6", procNetTable(7))
	writeFakeProcFile(t, root, "udp", procNetTable(9))
	writeFakeProcFile(t, root, "udp6", procNetTable(11))

	tcpCount, udpCount, err := procNetConnectionsCount(root)
	if err != nil {
		t.Fatalf("procNetConnectionsCount failed: %v", err)
	}
	// TCP = inuse(118) + tw(217) + TCP6 inuse(5)，即"所有 TCP socket，含 TIME_WAIT"
	if tcpCount != 340 {
		t.Errorf("expected tcp=340 (118+217+5), got %d", tcpCount)
	}
	// UDP = inuse(3) + UDP6 inuse(6)
	if udpCount != 9 {
		t.Errorf("expected udp=9 (3+6), got %d", udpCount)
	}
}

func TestProcNetConnectionsCountIncludesTimeWait(t *testing.T) {
	root := t.TempDir()
	writeFakeProcFile(t, root, "sockstat", liveSockstat)

	tcpCount, udpCount, err := procNetConnectionsCount(root)
	if err != nil {
		t.Fatalf("procNetConnectionsCount failed: %v", err)
	}
	// 契约：TCP 必须把 TIME_WAIT 算进去（inuse 118 + tw 217），
	// 只报 inuse 会丢掉 65% 的 TCP socket，与旧的 /proc/net/tcp 行数语义不符。
	if tcpCount != 335 {
		t.Errorf("expected tcp=335 (118 inuse + 217 tw), got %d", tcpCount)
	}
	// sockstat6 缺失只影响 IPv6 部分，不应导致整体失败或回退
	if udpCount != 3 {
		t.Errorf("expected udp=3, got %d", udpCount)
	}
}

func TestProcNetConnectionsCountTimeWaitIsOptional(t *testing.T) {
	root := t.TempDir()
	// 有的内核/容器不输出 tw 字段：只算 inuse，不能因此判失败退回整表解析
	writeFakeProcFile(t, root, "sockstat",
		"TCP: inuse 118 orphan 0 alloc 218 mem 216\nUDP: inuse 3 mem 130\n")
	writeFakeProcFile(t, root, "tcp", procNetTable(4))

	tcpCount, udpCount, err := procNetConnectionsCount(root)
	if err != nil {
		t.Fatalf("procNetConnectionsCount failed: %v", err)
	}
	if tcpCount != 118 {
		t.Errorf("expected tcp=118 (inuse only when tw is absent), got %d", tcpCount)
	}
	if udpCount != 3 {
		t.Errorf("expected udp=3, got %d", udpCount)
	}
}

func TestProcNetConnectionsCountMatchesTableScan(t *testing.T) {
	// sockstat 路径与整表解析路径对同一份数据必须给出同样的数：
	// 334 行 /proc/net/tcp + 6 行 /proc/net/tcp6（各含 1 行表头）= 335 + 5 个 socket
	sockstatRoot := t.TempDir()
	writeFakeProcFile(t, sockstatRoot, "sockstat", liveSockstat)
	writeFakeProcFile(t, sockstatRoot, "sockstat6", liveSockstat6)
	writeFakeProcFile(t, sockstatRoot, "tcp", procNetTable(335))
	writeFakeProcFile(t, sockstatRoot, "tcp6", procNetTable(5))
	writeFakeProcFile(t, sockstatRoot, "udp", procNetTable(3))
	writeFakeProcFile(t, sockstatRoot, "udp6", procNetTable(6))

	tableRoot := t.TempDir()
	writeFakeProcFile(t, tableRoot, "tcp", procNetTable(335))
	writeFakeProcFile(t, tableRoot, "tcp6", procNetTable(5))
	writeFakeProcFile(t, tableRoot, "udp", procNetTable(3))
	writeFakeProcFile(t, tableRoot, "udp6", procNetTable(6))

	sockTCP, sockUDP, err := procNetConnectionsCount(sockstatRoot)
	if err != nil {
		t.Fatalf("sockstat path failed: %v", err)
	}
	tableTCP, tableUDP, err := procNetConnectionsCount(tableRoot)
	if err != nil {
		t.Fatalf("table path failed: %v", err)
	}

	if sockTCP != tableTCP || sockUDP != tableUDP {
		t.Errorf("sockstat path returned tcp=%d udp=%d, table path returned tcp=%d udp=%d",
			sockTCP, sockUDP, tableTCP, tableUDP)
	}
	if sockTCP != 340 || sockUDP != 9 {
		t.Errorf("expected tcp=340 udp=9 from both paths, got tcp=%d udp=%d", sockTCP, sockUDP)
	}
}

func TestProcNetConnectionsCountFallsBackToTableScan(t *testing.T) {
	tests := []struct {
		name     string
		sockstat string // 空字符串表示不创建 sockstat 文件
	}{
		{name: "sockstat absent"},
		{name: "sockstat malformed", sockstat: "TCP: inuse abc orphan 0 tw 222\nUDP: inuse 3 mem 130\n"},
		{name: "sockstat malformed tw", sockstat: "TCP: inuse 118 orphan 0 tw xyz\nUDP: inuse 3 mem 130\n"},
		{name: "sockstat missing udp field", sockstat: "sockets: used 422\nTCP: inuse 118 orphan 0 tw 217\n"},
		{name: "sockstat without inuse fields", sockstat: "sockets: used 422\nTCP: orphan 0 tw 222\nUDP: mem 130\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if tt.sockstat != "" {
				writeFakeProcFile(t, root, "sockstat", tt.sockstat)
			}
			writeFakeProcFile(t, root, "tcp", procNetTable(4))
			writeFakeProcFile(t, root, "tcp6", procNetTable(1))
			writeFakeProcFile(t, root, "udp", procNetTable(2))
			writeFakeProcFile(t, root, "udp6", procNetTable(3))

			tcpCount, udpCount, err := procNetConnectionsCount(root)
			if err != nil {
				t.Fatalf("procNetConnectionsCount failed: %v", err)
			}
			if tcpCount != 5 {
				t.Errorf("expected tcp=5 from table scan, got %d", tcpCount)
			}
			if udpCount != 5 {
				t.Errorf("expected udp=5 from table scan, got %d", udpCount)
			}
		})
	}
}

func TestParseSockstatFileReportsMissingFields(t *testing.T) {
	root := t.TempDir()
	writeFakeProcFile(t, root, "sockstat", "sockets: used 422\n")

	if _, _, err := parseSockstatFile(filepath.Join(root, "net", "sockstat"), "TCP:", "UDP:"); err == nil {
		t.Fatal("expected error for sockstat without inuse fields, got nil")
	}
}

func TestConnectionsCount(t *testing.T) {
	tcpCount, udpCount, err := ConnectionsCount()
	if err != nil {
		t.Fatalf("ConnectionsCount failed: %v", err)
	}

	if tcpCount < 0 {
		t.Errorf("Expected non-negative TCP count, got %d", tcpCount)
	}

	if udpCount < 0 {
		t.Errorf("Expected non-negative UDP count, got %d", udpCount)
	}

	t.Logf("TCP connections: %d, UDP connections: %d", tcpCount, udpCount)
}

func TestConnectionsCountCombinesProcAndFallbackErrors(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("proc net fast path only runs on linux")
	}

	fallbackErr := errors.New("fallback unavailable")
	fallback := func() (int, int, error) {
		return 0, 0, fallbackErr
	}

	tcpCount, udpCount, err := connectionsCountWithProcFallback(t.TempDir(), fallback)
	if err == nil {
		t.Fatal("expected combined error, got nil")
	}
	if tcpCount != 0 || udpCount != 0 {
		t.Fatalf("expected zero counts on failure, got tcp=%d udp=%d", tcpCount, udpCount)
	}
	if !errors.Is(err, fallbackErr) {
		t.Fatalf("expected combined error to wrap fallback error, got %v", err)
	}

	errText := err.Error()
	for _, want := range []string{"proc net fast path failed", "no proc net files found", "gopsutil fallback failed"} {
		if !strings.Contains(errText, want) {
			t.Fatalf("expected error %q to contain %q", errText, want)
		}
	}
}

func TestParseNics(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected map[string]struct{}
	}{
		{
			name:     "empty string",
			input:    "",
			expected: nil,
		},
		{
			name:  "single nic",
			input: "eth0",
			expected: map[string]struct{}{
				"eth0": {},
			},
		},
		{
			name:  "multiple nics",
			input: "eth0,wlan0,enp0s3",
			expected: map[string]struct{}{
				"eth0":   {},
				"wlan0":  {},
				"enp0s3": {},
			},
		},
		{
			name:  "nics with spaces",
			input: " eth0 , wlan0 , enp0s3 ",
			expected: map[string]struct{}{
				"eth0":   {},
				"wlan0":  {},
				"enp0s3": {},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseNics(tt.input)

			if tt.expected == nil && result != nil {
				t.Errorf("Expected nil, got %v", result)
				return
			}

			if tt.expected != nil && result == nil {
				t.Errorf("Expected %v, got nil", tt.expected)
				return
			}

			if len(result) != len(tt.expected) {
				t.Errorf("Expected %d items, got %d", len(tt.expected), len(result))
				return
			}

			for key := range tt.expected {
				if _, exists := result[key]; !exists {
					t.Errorf("Expected key %s not found in result", key)
				}
			}
		})
	}
}

func TestShouldInclude(t *testing.T) {
	tests := []struct {
		name        string
		nicName     string
		includeNics map[string]struct{}
		excludeNics map[string]struct{}
		expected    bool
	}{
		{
			name:        "loopback interface should be excluded",
			nicName:     "lo",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "docker interface should be excluded",
			nicName:     "docker0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "normal interface with no filters",
			nicName:     "eth0",
			includeNics: nil,
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "interface in include list",
			nicName: "eth0",
			includeNics: map[string]struct{}{
				"eth0": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "interface not in include list",
			nicName: "wlan0",
			includeNics: map[string]struct{}{
				"eth0": {},
			},
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "interface in exclude list",
			nicName:     "eth0",
			includeNics: nil,
			excludeNics: map[string]struct{}{
				"eth0": {},
			},
			expected: false,
		},
		{
			name:        "interface not in exclude list",
			nicName:     "wlan0",
			includeNics: nil,
			excludeNics: map[string]struct{}{
				"eth0": {},
			},
			expected: true,
		},
		// 显式 include 优先于"默认排除虚拟网卡"：lo/br/veth/tap 这类名字默认不统计，
		// 但显式点名时必须能选中 —— 否则 --include-nics lo 这种写法永远无效。
		{
			name:    "loopback explicitly included",
			nicName: "lo",
			includeNics: map[string]struct{}{
				"lo": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "bridge explicitly included",
			nicName: "br0",
			includeNics: map[string]struct{}{
				"br0": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "virtual interface selected by pattern",
			nicName: "veth1a2b3c",
			includeNics: map[string]struct{}{
				"veth*": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		{
			name:    "container tap explicitly included",
			nicName: "tap0",
			includeNics: map[string]struct{}{
				"tap*": {},
			},
			excludeNics: nil,
			expected:    true,
		},
		// 显式 exclude 仍然优先于显式 include：两个都点名时，"不要"是更强的意图。
		{
			name:    "explicit exclude beats explicit include",
			nicName: "br0",
			includeNics: map[string]struct{}{
				"br*": {},
			},
			excludeNics: map[string]struct{}{
				"br0": {},
			},
			expected: false,
		},
		{
			name:    "exclude pattern beats a broad include pattern",
			nicName: "veth9",
			includeNics: map[string]struct{}{
				"veth*": {},
			},
			excludeNics: map[string]struct{}{
				"veth9": {},
			},
			expected: false,
		},
		// 没有 include 时默认行为不变：虚拟网卡依旧被排除。
		{
			name:        "bridge excluded by default",
			nicName:     "br0",
			includeNics: nil,
			excludeNics: nil,
			expected:    false,
		},
		{
			name:    "include list still limits the set",
			nicName: "docker0",
			includeNics: map[string]struct{}{
				"eth*": {},
			},
			excludeNics: nil,
			expected:    false,
		},
		{
			name:        "interface with wildcard pattern in exclude list",
			nicName:     "tun0",
			includeNics: nil,
			excludeNics: map[string]struct{}{
				"tun*": {},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := shouldInclude(tt.nicName, tt.includeNics, tt.excludeNics)
			if result != tt.expected {
				t.Errorf("Expected %v, got %v", tt.expected, result)
			}
		})
	}
}

func useNetworkSpeedFixture(t *testing.T) {
	t.Helper()
	isolateNetworkSpeedSample(t)
	month, include, exclude := flags.MonthRotate, flags.IncludeNics, flags.ExcludeNics
	t.Cleanup(func() { flags.MonthRotate, flags.IncludeNics, flags.ExcludeNics = month, include, exclude })
	flags.MonthRotate, flags.IncludeNics, flags.ExcludeNics = 0, "", ""
	if runtime.GOOS != "linux" {
		return
	}

	// A network namespace may only have loopback. Exercise both Linux readers
	// against the same counters regardless of the host's current interfaces.
	root := t.TempDir()
	writeFakeProcFile(t, root, "dev", `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1111 1 0 0 0 0 0 0 2222 1 0 0 0 0 0 0
  eth0: 3333 2 0 0 0 0 0 0 4444 2 0 0 0 0 0 0
  eth1: 1000 3 0 0 0 0 0 0 2000 3 0 0 0 0 0 0
`)
	t.Setenv("HOST_PROC", root)
	old := procNetDevPath
	procNetDevPath = filepath.Join(root, "net", "dev")
	t.Cleanup(func() { procNetDevPath = old })
}

func TestNetworkSpeedFallback(t *testing.T) {
	useNetworkSpeedFixture(t)
	up, down, tx, rx, err := getNetworkSpeedFallback(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tx != 0 || rx != 0 {
		t.Fatal("first sample invented a rate")
	}
	if runtime.GOOS == "linux" && (up != 6444 || down != 4333) {
		t.Fatalf("unexpected totals %d/%d", up, down)
	}
}

func TestNetworkSpeedWithoutMonthRotate(t *testing.T) {
	useNetworkSpeedFixture(t)
	up, down, cycleUp, cycleDown, _, _, err := NetworkSpeed()
	if err != nil {
		t.Fatal(err)
	}
	if cycleUp != 0 || cycleDown != 0 {
		t.Fatalf("unexpected cycle traffic %d/%d", cycleUp, cycleDown)
	}
	if runtime.GOOS == "linux" && (up != 6444 || down != 4333) {
		t.Fatalf("unexpected totals %d/%d", up, down)
	}
}

func TestNetworkSpeedWithMonthRotate(t *testing.T) {
	useNetworkSpeedFixture(t)
	flags.MonthRotate = 1
	old := netstatic.SaveFilePath
	netstatic.SaveFilePath = filepath.Join(t.TempDir(), "net_static.json")
	t.Cleanup(func() {
		if err := netstatic.Stop(); err != nil {
			t.Error(err)
		}
		netstatic.SaveFilePath = old
	})
	up, down, cycleUp, cycleDown, _, _, err := NetworkSpeed()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && (up != 6444 || down != 4333) {
		t.Fatalf("cycle replaced kernel totals %d/%d", up, down)
	}
	if cycleUp != 0 || cycleDown != 0 {
		t.Fatalf("fresh cycle copied kernel totals %d/%d", cycleUp, cycleDown)
	}
}

func TestNetworkSpeedWithNicFilters(t *testing.T) {
	useNetworkSpeedFixture(t)
	flags.ExcludeNics = "lo,docker0"
	if runtime.GOOS == "linux" {
		flags.ExcludeNics += ",eth1"
	}
	up, down, _, _, _, _, err := NetworkSpeed()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && (up != 4444 || down != 3333) {
		t.Fatalf("wrong filtered totals %d/%d", up, down)
	}
}
