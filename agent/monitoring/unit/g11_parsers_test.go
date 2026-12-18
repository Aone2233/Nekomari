package monitoring

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	gnet "github.com/shirou/gopsutil/v4/net"
)

// G11 replaced three /proc text parsers with pooled reads and byte scanning.
// These tests are the reason the replacement is allowed to ship: each new parser
// is compared against the implementation it replaced, on fixtures that include
// the malformed shapes, and on the real /proc file when there is one.

// --- references (the pre-G11 implementations, kept as the oracle) ---

func refParseMeminfo(t *testing.T, path string) *ProcMemInfo {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("reference open: %v", err)
	}
	defer file.Close()

	info := &ProcMemInfo{Seen: make(map[string]bool)}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		val, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil {
			continue
		}
		if val > (^uint64(0))/1024 {
			continue
		}
		val *= 1024
		info.Seen[key] = true
		switch key {
		case "MemTotal":
			info.MemTotal = val
		case "MemFree":
			info.MemFree = val
		case "MemAvailable":
			info.MemAvailable = val
		case "Buffers":
			info.Buffers = val
		case "Cached":
			info.Cached = val
		case "SwapTotal":
			info.SwapTotal = val
		case "SwapFree":
			info.SwapFree = val
		case "SwapCached":
			info.SwapCached = val
		case "Shmem":
			info.Shmem = val
		case "SReclaimable":
			info.SReclaimable = val
		case "Zswap":
			info.Zswap = val
		case "Zswapped":
			info.Zswapped = val
		}
	}
	return info
}

func refParseSockstat(t *testing.T, path, tcpKey, udpKey string) (tcpCount, udpCount int, err error) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer file.Close()

	var haveTCP, haveUDP bool
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		var target *int
		var found *bool
		switch fields[0] {
		case tcpKey:
			target, found = &tcpCount, &haveTCP
		case udpKey:
			target, found = &udpCount, &haveUDP
		default:
			continue
		}
		isTCPLine := fields[0] == tcpKey
		total := 0
		haveInuse := false
		for i := 1; i+1 < len(fields); i++ {
			field := fields[i]
			if field == "inuse" {
				haveInuse = true
			} else if field != "tw" || !isTCPLine {
				continue
			}
			n, convErr := strconv.Atoi(fields[i+1])
			if convErr != nil {
				return 0, 0, convErr
			}
			total += n
		}
		if !haveInuse {
			return 0, 0, errMissingCounts
		}
		*target = total
		*found = true
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, err
	}
	if !haveTCP || !haveUDP {
		return 0, 0, errMissingCounts
	}
	return tcpCount, udpCount, nil
}

var errMissingCounts = &countsError{}

type countsError struct{}

func (*countsError) Error() string { return "missing counts" }

// --- meminfo ---

func TestProcMeminfoMatchesTheScannerParser(t *testing.T) {
	const fixture = "MemTotal:       16316560 kB\n" +
		"MemFree:          123456 kB\n" +
		"MemAvailable:    9876543 kB\n" +
		"Buffers:          123456 kB\n" +
		"Cached:          2345678 kB\n" +
		"SwapCached:            0 kB\n" +
		"SwapTotal:       8388608 kB\n" +
		"SwapFree:        8388608 kB\n" +
		"Shmem:            123456 kB\n" +
		"SReclaimable:     234567 kB\n" +
		"Zswap:                 0 kB\n" +
		"Active:          5678901 kB\n" + // tracked field absent from the table
		"Malformed         123 kB\n" + // no colon
		"NoValue:\n" +
		"Zero: 0\n" +
		"Overflow: 99999999999999999999999 kB\n" +
		"Zswapped: 7\n" +
		"Trailing:   42\n" +
		"CRLF: 42 kB\r\n"

	dir := t.TempDir()
	path := filepath.Join(dir, "meminfo")
	if err := os.WriteFile(path, []byte(fixture), 0o644); err != nil {
		t.Fatal(err)
	}

	compareMeminfo(t, path, refParseMeminfo(t, path))
}

func TestProcMeminfoMatchesOnTheRealFile(t *testing.T) {
	path := "/proc/meminfo"
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no procfs: %v", err)
	}
	compareMeminfo(t, path, refParseMeminfo(t, path))
}

func compareMeminfo(t *testing.T, path string, want *ProcMemInfo) {
	t.Helper()
	if dir := filepath.Dir(path); path != "/proc/meminfo" {
		old := flags.HostProc
		flags.HostProc = dir
		t.Cleanup(func() { flags.HostProc = old })
	}
	got, err := ReadProcMeminfo()
	if err != nil {
		t.Fatalf("ReadProcMeminfo(%s): %v", path, err)
	}
	fields := map[string][2]uint64{
		"MemTotal":     {got.MemTotal, want.MemTotal},
		"MemFree":      {got.MemFree, want.MemFree},
		"MemAvailable": {got.MemAvailable, want.MemAvailable},
		"Buffers":      {got.Buffers, want.Buffers},
		"Cached":       {got.Cached, want.Cached},
		"SwapTotal":    {got.SwapTotal, want.SwapTotal},
		"SwapFree":     {got.SwapFree, want.SwapFree},
		"SwapCached":   {got.SwapCached, want.SwapCached},
		"Shmem":        {got.Shmem, want.Shmem},
		"SReclaimable": {got.SReclaimable, want.SReclaimable},
		"Zswap":        {got.Zswap, want.Zswap},
		"Zswapped":     {got.Zswapped, want.Zswapped},
	}
	for name, pair := range fields {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, scanner parser said %d", name, pair[0], pair[1])
		}
	}
	for _, f := range meminfoFields {
		if got.Seen[f.name] != want.Seen[f.name] {
			t.Errorf("Seen[%q] = %v, scanner parser said %v", f.name, got.Seen[f.name], want.Seen[f.name])
		}
	}
}

// --- sockstat ---

func TestParseSockstatMatchesTheScannerParser(t *testing.T) {
	cases := map[string]string{
		"normal":      "sockets: used 292\nTCP: inuse 25 orphan 0 tw 28 alloc 54 mem 214\nUDP: inuse 2 mem 263\nUDPLITE: inuse 0\nRAW: inuse 0\nFRAG: inuse 0 memory 0\n",
		"ipv6":        "TCP6: inuse 4\nUDP6: inuse 1\n",
		"no tw":       "TCP: inuse 7 orphan 0\nUDP: inuse 3 mem 1\n",
		"missing udp": "TCP: inuse 7\n",
		"no inuse":    "TCP: orphan 0 tw 2\nUDP: inuse 3\n",
		"garbage":     "TCP: inuse abc\nUDP: inuse 3\n",
		"blank":       "\n\nTCP: inuse 1\nUDP: inuse 2\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "sockstat")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			tcpKey, udpKey := "TCP:", "UDP:"
			if strings.Contains(body, "TCP6:") {
				tcpKey, udpKey = "TCP6:", "UDP6:"
			}
			wantTCP, wantUDP, wantErr := refParseSockstat(t, path, tcpKey, udpKey)
			gotTCP, gotUDP, gotErr := parseSockstatFile(path, tcpKey, udpKey)
			if (gotErr != nil) != (wantErr != nil) {
				t.Fatalf("error = %v, scanner parser said %v", gotErr, wantErr)
			}
			if gotErr != nil {
				return
			}
			if gotTCP != wantTCP || gotUDP != wantUDP {
				t.Fatalf("tcp/udp = %d/%d, scanner parser said %d/%d", gotTCP, gotUDP, wantTCP, wantUDP)
			}
		})
	}
}

func TestParseSockstatMatchesOnTheRealFile(t *testing.T) {
	for _, pair := range [][3]string{
		{"/proc/net/sockstat", "TCP:", "UDP:"},
		{"/proc/net/sockstat6", "TCP6:", "UDP6:"},
	} {
		path, tcpKey, udpKey := pair[0], pair[1], pair[2]
		if _, err := os.Stat(path); err != nil {
			t.Skipf("no %s: %v", path, err)
		}
		wantTCP, wantUDP, wantErr := refParseSockstat(t, path, tcpKey, udpKey)
		gotTCP, gotUDP, gotErr := parseSockstatFile(path, tcpKey, udpKey)
		if (gotErr != nil) != (wantErr != nil) {
			t.Fatalf("%s: error = %v, scanner parser said %v", path, gotErr, wantErr)
		}
		if gotErr == nil && (gotTCP != wantTCP || gotUDP != wantUDP) {
			t.Fatalf("%s: tcp/udp = %d/%d, scanner parser said %d/%d", path, gotTCP, gotUDP, wantTCP, wantUDP)
		}
	}
}

// --- network interfaces ---

func TestShouldIncludeNameMatchesShouldInclude(t *testing.T) {
	sets := []map[string]struct{}{
		nil,
		{"lo": {}},
		{"eth0": {}},
		{"docker0": {}, "br-1": {}},
		{"*0": {}},
		{"eth*": {}},
		{"lo": {}, "eth0": {}},
	}
	names := []string{"lo", "eth0", "eth1", "docker0", "br-1", "br0", "veth9", "ens18", "wlan0", "tap0", "virbr0", "vmbr1"}
	for _, include := range sets {
		for _, exclude := range sets {
			for _, name := range names {
				want := shouldInclude(name, include, exclude)
				got := shouldIncludeName([]byte(name), include, exclude)
				if got != want {
					t.Fatalf("shouldIncludeName(%q, include=%v, exclude=%v) = %v, shouldInclude said %v", name, include, exclude, got, want)
				}
			}
		}
	}
}

// TestProcNetworkSampleMatchesGopsutil compares against the library the report
// used before G11, on a fixed file: gopsutil honours HOST_PROC, so both sides
// read the same bytes and the comparison can be exact. A live comparison would
// race with the host's own traffic — an early version of this test failed by
// 56 bytes for exactly that reason.
func TestProcNetworkSampleMatchesGopsutil(t *testing.T) {
	const body = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1111 1 0 0 0 0 0 0 2222 1 0 0 0 0 0 0
  eth0: 3333 2 0 0 0 0 0 0 4444 2 0 0 0 0 0 0
docker0: 5555 3 0 0 0 0 0 0 6666 3 0 0 0 0 0 0
br-abc: 7777 4 0 0 0 0 0 0 8888 4 0 0 0 0 0 0
eth0:1: 9999 5 0 0 0 0 0 0 1010 5 0 0 0 0 0 0
`
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "net"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "net", "dev")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOST_PROC", dir)
	old := procNetDevPath
	procNetDevPath = path
	t.Cleanup(func() { procNetDevPath = old })

	sets := []map[string]struct{}{
		nil,
		{"lo": {}},
		{"docker0": {}},
		{"*0": {}},
		{"eth0": {}},
	}
	for _, include := range sets {
		for _, exclude := range sets {
			wantUp, wantDown, wantNames := gopsutilSample(t, include, exclude)
			up, down, names, err := procNetworkSample(include, exclude)
			if err != nil {
				t.Fatalf("procNetworkSample(include=%v, exclude=%v): %v", include, exclude, err)
			}
			if up != wantUp || down != wantDown {
				t.Fatalf("include=%v exclude=%v: up/down = %d/%d, gopsutil said %d/%d", include, exclude, up, down, wantUp, wantDown)
			}
			sort.Strings(names)
			if got := strings.Join(names, ","); got != wantNames {
				t.Fatalf("include=%v exclude=%v: names = %v, gopsutil said %s", include, exclude, names, wantNames)
			}
		}
	}
}

// TestProcNetworkSampleMatchesGopsutilLive is the live half: the numbers must
// agree with the library on the real file too, within the traffic that flows
// between the two reads.
func TestProcNetworkSampleMatchesGopsutilLive(t *testing.T) {
	if procNetDevPath == "" {
		t.Skip("no procfs")
	}
	if _, err := os.Stat(procNetDevPath); err != nil {
		t.Skipf("no %s: %v", procNetDevPath, err)
	}
	wantUp, wantDown, wantNames := gopsutilSample(t, nil, nil)
	up, down, names, err := procNetworkSample(nil, nil)
	if err != nil {
		t.Fatalf("procNetworkSample: %v", err)
	}
	sort.Strings(names)
	if got := strings.Join(names, ","); got != wantNames {
		t.Fatalf("names = %s, gopsutil said %s", got, wantNames)
	}
	tolerance := uint64(1 << 20)
	if diff := absDiff(up, wantUp); diff > tolerance {
		t.Fatalf("up = %d, gopsutil said %d (diff %d)", up, wantUp, diff)
	}
	if diff := absDiff(down, wantDown); diff > tolerance {
		t.Fatalf("down = %d, gopsutil said %d (diff %d)", down, wantDown, diff)
	}
}

func absDiff(a, b uint64) uint64 {
	if a > b {
		return a - b
	}
	return b - a
}

// gopsutilSample is the reference: the same numbers the report read before G11.
func gopsutilSample(t *testing.T, include, exclude map[string]struct{}) (up, down uint64, names string) {
	t.Helper()
	counters, err := gnet.IOCounters(true)
	if err != nil {
		t.Fatalf("gopsutil: %v", err)
	}
	var selected []string
	for _, c := range counters {
		if shouldInclude(c.Name, include, exclude) {
			selected = append(selected, c.Name)
			up += c.BytesSent
			down += c.BytesRecv
		}
	}
	sort.Strings(selected)
	return up, down, strings.Join(selected, ",")
}

func TestProcNetworkSampleRejectsTruncatedCounters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dev")
	body := "Inter-|   Receive                                                |  Transmit\n" +
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
		"  eth0: 1 2 3\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	old := procNetDevPath
	procNetDevPath = path
	t.Cleanup(func() { procNetDevPath = old })

	if _, _, _, err := procNetworkSample(nil, nil); err == nil {
		t.Fatal("a truncated counter line must be rejected, not partly read")
	}
}

// --- budgets ---

func TestProcMeminfoAllocationBudget(t *testing.T) {
	if _, err := os.Stat("/proc/meminfo"); err != nil {
		t.Skipf("no procfs: %v", err)
	}
	ReadProcMeminfo()
	allocs := testing.AllocsPerRun(20, func() { ReadProcMeminfo() })
	// The scanner parser allocated 125 objects per report (two per line plus the
	// map); the pooled parser allocates the struct, the map and its buckets.
	if allocs > 12 {
		t.Fatalf("ReadProcMeminfo allocates %.0f objects, budget is 12 (pre-G11 was 125)", allocs)
	}
}

func TestCollectNetworkSampleAllocationBudget(t *testing.T) {
	if procNetDevPath == "" {
		t.Skip("no procfs")
	}
	include := parseNics("")
	exclude := parseNics("lo,docker0")
	collectNetworkSample(include, exclude)
	allocs := testing.AllocsPerRun(20, func() { collectNetworkSample(include, exclude) })
	// gopsutil allocated 48 objects for the same numbers (one struct and one
	// name per interface); the direct parser allocates the selected names, the
	// slice and the sort.
	if allocs > 12 {
		t.Fatalf("collectNetworkSample allocates %.0f objects, budget is 12 (pre-G11 was 48)", allocs)
	}
}

// --- benchmarks ---

func BenchmarkG11Meminfo(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := ReadProcMeminfo(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkG11Sockstat(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, err := parseSockstatFile("/proc/net/sockstat", "TCP:", "UDP:"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkG11NetworkSample(b *testing.B) {
	include := parseNics("")
	exclude := parseNics("lo,docker0")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, _, err := collectNetworkSample(include, exclude); err != nil {
			b.Fatal(err)
		}
	}
}
