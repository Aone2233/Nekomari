package monitoring

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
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
