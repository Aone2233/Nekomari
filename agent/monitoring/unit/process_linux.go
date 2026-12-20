//go:build !windows
// +build !windows

package monitoring

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"strconv"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// G3: os.ReadDir allocates one DirEntry per /proc entry, sorts them, and pays a
// string-heavy walk. Measured on this host: 71 us at 151 processes, 1.72 ms at
// 5,000 -- against 0.72 ms for a single-buffer getdents scan that only counts
// numeric names (2.4x). A 5,000-process host at the 5 s interval spends ~30 s of
// CPU a day just counting processes.
//
// The scan buffer is pooled: 64 KiB per report would be ~1.1 GB a day of garbage
// for a number read once per tick.
const procScanBufferSize = 64 << 10

var (
	procScanBufferPool = sync.Pool{New: func() any {
		buf := make([]byte, procScanBufferSize)
		return &buf
	}}
)

// Linux returns variable-length records. Only the header has a fixed size.
const (
	direntLenOffset  = int(unsafe.Offsetof(unix.Dirent{}.Reclen))
	direntNameOffset = int(unsafe.Offsetof(unix.Dirent{}.Name))
)

// ProcessCount returns the number of running processes.
func ProcessCount() (count int) {
	return processCountLinux()
}

func processCountLinux() (count int) {
	procDir := procDirectory()
	if count, err := countNumericProcEntries(procDir); err == nil {
		return count
	}
	// Fallback for a pseudo-proc or a kernel that refuses getdents on the
	// directory: the pre-G3 path, kept as the reference implementation.
	return countNumericProcEntriesReadDir(procDir)
}

func procDirectory() string {
	if flags.HostProc != "" {
		if info, err := os.Stat(flags.HostProc); err == nil && info.IsDir() {
			return flags.HostProc
		}
	}
	return "/proc"
}

// countNumericProcEntries counts entries whose name is entirely decimal digits --
// the shape of a PID -- without allocating a string per entry.
func countNumericProcEntries(dir string) (int, error) {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, err
	}
	defer unix.Close(fd)

	bufp, _ := procScanBufferPool.Get().(*[]byte)
	buf := *bufp
	defer procScanBufferPool.Put(bufp)

	count := 0
	for {
		n, err := unix.Getdents(fd, buf)
		if err != nil {
			return 0, err
		}
		if n <= 0 {
			return count, nil
		}
		for offset := 0; offset < n; {
			// The last record can be much smaller than sizeof(unix.Dirent).
			// Read only d_reclen, even at the end of a full scan buffer.
			if n-offset <= direntNameOffset {
				return 0, errors.New("procfs: truncated dirent header")
			}
			recordLen := int(binary.NativeEndian.Uint16(buf[offset+direntLenOffset : n]))
			if recordLen <= direntNameOffset || recordLen > n-offset {
				return 0, errors.New("procfs: truncated dirent record")
			}
			name := buf[offset+direntNameOffset : offset+recordLen]
			if nul := bytes.IndexByte(name, 0); nul >= 0 {
				name = name[:nul]
			}
			if isNumericPID(name) {
				count++
			}
			offset += recordLen
		}
	}
}

func isNumericPID(name []byte) bool {
	if len(name) == 0 || len(name) > 10 {
		return false
	}
	for _, b := range name {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

// countNumericProcEntriesReadDir is the pre-G3 implementation: the fallback for
// a failed scan, and the reference the scale test compares against.
func countNumericProcEntriesReadDir(procDir string) (count int) {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return 0
	}
	for _, entry := range entries {
		if _, err := strconv.ParseInt(entry.Name(), 10, 64); err == nil {
			count++
		}
	}
	return count
}
