package monitoring

import (
	"bytes"
	"io"
	"os"
	"sync"
)

// G11: every report re-reads a handful of /proc files and parsed them with
// bufio.Scanner plus strings.Fields. Measured on 2026-12-18, those parsers were
// 70% of the report's allocations (125 for /proc/meminfo alone, two per line)
// and 32% of its CPU, against a floor of 8 us and 3 allocations for the same
// open-and-read with no parsing at all.
//
// This file is that floor: one pooled buffer, one read, byte-level scanning.
// The parsers below never build a string per line, and the only strings that
// escape are the interface names the report actually carries.
const procReadBufferSize = 32 << 10

var procReadBufferPool = sync.Pool{New: func() any {
	buf := make([]byte, procReadBufferSize)
	return &buf
}}

// withProcFile hands the contents of path to fn in a pooled buffer.
//
// A file larger than the pool is read again with os.ReadFile rather than
// truncated: every file read here is a few kilobytes, and the fallback is what
// keeps "larger than expected" from becoming a wrong number that looks
// plausible.
func withProcFile(path string, fn func([]byte) error) error {
	bufp, _ := procReadBufferPool.Get().(*[]byte)
	buf := *bufp
	defer procReadBufferPool.Put(bufp)

	file, err := os.Open(path)
	if err != nil {
		return err
	}
	n, err := readFullyInto(file, buf)
	file.Close()
	if err != nil {
		return err
	}
	if n == len(buf) {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return fn(data)
	}
	return fn(buf[:n])
}

// readFullyInto fills buf and reports how many bytes it holds.
func readFullyInto(file *os.File, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := file.Read(buf[n:])
		n += m
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		if m == 0 {
			return n, nil
		}
	}
	return n, nil
}

// nextLine splits one line off data and returns the remainder.
func nextLine(data []byte) (line, rest []byte) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return data[:i], data[i+1:]
	}
	return data, nil
}

// tokenScanner walks the whitespace-separated tokens of a /proc line without
// allocating: the tokens are sub-slices of the read buffer.
type tokenScanner struct {
	data []byte
}

func newTokenScanner(data []byte) tokenScanner { return tokenScanner{data: data} }

func (t *tokenScanner) next() ([]byte, bool) {
	for len(t.data) > 0 && isProcSpace(t.data[0]) {
		t.data = t.data[1:]
	}
	if len(t.data) == 0 {
		return nil, false
	}
	end := 0
	for end < len(t.data) && !isProcSpace(t.data[end]) {
		end++
	}
	token := t.data[:end]
	t.data = t.data[end:]
	return token, true
}

func isProcSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' }

// parseUintBytes parses the leading decimal digits of b and reports how many
// bytes it consumed. It stops at the first non-digit, which is what the /proc
// files here need: "1234 kB", "25", "0".
func parseUintBytes(b []byte) (value uint64, consumed int, ok bool) {
	for consumed < len(b) {
		c := b[consumed]
		if c < '0' || c > '9' {
			break
		}
		if value > (1<<64-1-uint64(c-'0'))/10 {
			return 0, 0, false
		}
		value = value*10 + uint64(c-'0')
		consumed++
	}
	return value, consumed, consumed > 0
}
