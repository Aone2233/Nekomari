package plugin

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// injectEntry is one plugin's registered HTML fragments. head is inserted
// before </head>, body before </body>, in every text/html response.
type injectEntry struct {
	short string
	head  string
	body  string
}

// htmlInjectHandler installs the HTML injection wrapper around the
// application handler. WebSocket upgrades pass through untouched because the
// response cannot be buffered.
func (m *Manager) htmlInjectHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isUpgradeRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		fragments := m.injectsSnapshot()
		if len(fragments) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		iw := newHTMLInjectWriter(w)
		next.ServeHTTP(iw, withoutPageValidators(r))
		iw.flushTo(r, fragments)
	})
}

// injectHTMLContent inserts the plugin head/body fragments into an HTML
// document: head before </head>, body before </body> with fallbacks to
// </html> and the document end. Tag matching is case-insensitive. Both places
// are looked up in the page as it was, so that a fragment which mentions such
// a tag does not attract the next one, and a page's own script is less likely
// to: the closing tags that count are the first </head> and the last </body>.
func injectHTMLContent(page []byte, fragments []*injectEntry) []byte {
	var head, tail strings.Builder
	for _, fragment := range fragments {
		head.WriteString(fragment.head)
		tail.WriteString(fragment.body)
	}
	headAt, tailAt := 0, len(page)
	if tags := findTag(page, "</head>"); len(tags) > 0 {
		headAt = tags[0]
	}
	if tags := findTag(page, "</body>"); len(tags) > 0 {
		tailAt = tags[len(tags)-1]
	} else if tags := findTag(page, "</html>"); len(tags) > 0 {
		tailAt = tags[len(tags)-1]
	}
	tailAt = max(tailAt, headAt)
	return slices.Concat(page[:headAt], []byte(head.String()), page[headAt:tailAt], []byte(tail.String()), page[tailAt:])
}

// findTag returns the positions of a tag in a page, in any case.
func findTag(page []byte, tag string) (positions []int) {
	for at := 0; at+len(tag) <= len(page); at++ {
		next := bytes.IndexByte(page[at:], tag[0])
		if next < 0 || at+next+len(tag) > len(page) {
			break
		}
		at += next
		if bytes.EqualFold(page[at:at+len(tag)], []byte(tag)) {
			positions = append(positions, at)
		}
	}
	return positions
}

// injectable reports whether a response is a complete HTML page to look at. A part of
// one, or one to save as a file, stays as it is.
func injectable(status int, header http.Header) bool {
	switch status {
	case http.StatusNoContent, http.StatusPartialContent, http.StatusNotModified:
		return false
	}
	disposition, _, _ := strings.Cut(header.Get("Content-Disposition"), ";")
	return isHTMLContentType(header.Get("Content-Type")) && !strings.EqualFold(strings.TrimSpace(disposition), "attachment")
}

// htmlInjectWriter captures only text/html responses so the registered
// plugin fragments can be injected before flushTo. Every other response is
// forwarded to the real writer unmodified as soon as its content type is
// known, so JSON, assets and streams are never buffered.
//
// The content type is read from the response header when set; otherwise the
// first bytes are sniffed with http.DetectContentType. Streaming responses
// (SSE / MJPEG / chunked feeds) switch to passthrough on the first Flush(),
// and responses larger than the buffer limit are forwarded unmodified.
type htmlInjectWriter struct {
	mu          sync.Mutex
	header      http.Header
	statusCode  int
	wroteHeader bool
	body        bytes.Buffer
	html        bool // decided: the response is text/html and buffered
	streaming   bool // switched to passthrough
	hijacked    bool
	limit       int
	underlying  http.ResponseWriter
}

func newHTMLInjectWriter(w http.ResponseWriter) *htmlInjectWriter {
	return &htmlInjectWriter{header: make(http.Header), statusCode: http.StatusOK, limit: maxHTMLInjectBufferBytes, underlying: w}
}

func (w *htmlInjectWriter) Header() http.Header { return w.header }

// Unwrap lets http.ResponseController reach the connection's deadlines.
func (w *htmlInjectWriter) Unwrap() http.ResponseWriter { return w.underlying }

func (w *htmlInjectWriter) WriteHeader(code int) {
	w.mu.Lock()
	if w.streaming {
		w.mu.Unlock()
		return
	}
	if !w.wroteHeader {
		w.statusCode = code
		w.wroteHeader = true
	}
	ct := w.header.Get("Content-Type")
	w.mu.Unlock()
	if ct != "" && !isHTMLContentType(ct) {
		w.passthrough()
	}
}

func (w *htmlInjectWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.streaming {
		w.mu.Unlock()
		return w.underlying.Write(p)
	}
	if !w.wroteHeader {
		w.statusCode = http.StatusOK
		w.wroteHeader = true
	}
	if !w.html {
		ct := w.header.Get("Content-Type")
		if ct == "" {
			ct = sniffContentType(w.body.Bytes(), p)
			if ct != "" {
				w.header.Set("Content-Type", ct)
			}
		}
		if ct != "" {
			if !isHTMLContentType(ct) {
				w.mu.Unlock()
				w.passthrough()
				return w.underlying.Write(p)
			}
			w.html = true
		}
	}
	if w.body.Len()+len(p) > w.limit {
		w.mu.Unlock()
		w.passthrough()
		return w.underlying.Write(p)
	}
	n, err := w.body.Write(p)
	w.mu.Unlock()
	return n, err
}

// passthrough forwards the buffered status/headers/body to the real writer
// and switches every later write to direct passthrough. The injection is
// skipped for the response.
func (w *htmlInjectWriter) passthrough() {
	w.mu.Lock()
	if w.streaming || w.hijacked {
		w.mu.Unlock()
		return
	}
	w.streaming = true
	status, header, body := w.statusCode, w.header.Clone(), append([]byte(nil), w.body.Bytes()...)
	w.mu.Unlock()
	w.writeThrough(status, header)
	_, _ = w.underlying.Write(body)
}

// flushTo finalizes a fully buffered response to r. HTML pages get the
// registered fragments injected, everything else is written through
// unmodified.
func (w *htmlInjectWriter) flushTo(r *http.Request, fragments []*injectEntry) {
	w.mu.Lock()
	if w.streaming || w.hijacked {
		w.mu.Unlock()
		return
	}
	w.streaming = true
	status, header, body := w.statusCode, w.header.Clone(), append([]byte(nil), w.body.Bytes()...)
	w.mu.Unlock()

	ct := header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(body)
		if isHTMLContentType(ct) {
			header.Set("Content-Type", ct)
		}
	}
	if injectable(status, header) {
		status, body = w.injectPage(r, status, header, body, fragments)
	}
	w.writeThrough(status, header)
	_, _ = w.underlying.Write(body)
}

// injectPage returns the page with the fragments, and makes the headers describe that
// page instead of the original one.
func (w *htmlInjectWriter) injectPage(r *http.Request, status int, header http.Header, body []byte, fragments []*injectEntry) (int, []byte) {
	if len(body) == 0 { // an answer to HEAD: it describes a page that is not at hand
		header.Del("Content-Length")
		header.Del("ETag")
		return status, body
	}
	page, ok := decodeBody(header, body, w.limit)
	if !ok {
		return status, body // an encoding that the host cannot undo
	}
	for _, name := range []string{"Content-Encoding", "Last-Modified", "Accept-Ranges"} {
		header.Del(name)
	}
	page = injectHTMLContent(page, fragments)
	if header.Get("ETag") != "" {
		sum := fnv.New64a()
		_, _ = sum.Write(page)
		tag := fmt.Sprintf("\"%x\"", sum.Sum64())
		header.Set("ETag", tag)
		if status == http.StatusOK && strings.Contains(r.Header.Get("If-None-Match"), tag) {
			return http.StatusNotModified, nil
		}
	}
	header.Set("Content-Length", strconv.Itoa(len(page)))
	return status, page
}

func (w *htmlInjectWriter) writeThrough(status int, header http.Header) {
	for name, values := range header {
		for _, value := range values {
			w.underlying.Header().Add(name, value)
		}
	}
	w.underlying.WriteHeader(status)
}

// isHTMLContentType reports whether the MIME type is HTML, with or without
// parameters such as charset.
func isHTMLContentType(ct string) bool {
	return strings.Contains(strings.ToLower(ct), "text/html")
}

// sniffContentType decides the content type of a response from the header
// value when available, otherwise from the first bytes via
// http.DetectContentType. An empty result means the type is not decidable
// yet; buffering continues.
func sniffContentType(buffered, next []byte) string {
	const sniffLength = 512
	total := buffered
	if len(total) < sniffLength {
		room := sniffLength - len(total)
		if len(next) > room {
			next = next[:room]
		}
		total = append(append([]byte(nil), total...), next...)
	}
	return http.DetectContentType(total)
}

func (w *htmlInjectWriter) Flush() {
	w.passthrough()
	if flusher, ok := w.underlying.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *htmlInjectWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.mu.Lock()
	w.hijacked = true
	w.mu.Unlock()
	hijacker, ok := w.underlying.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("plugin HTML injector does not support hijacking")
	}
	return hijacker.Hijack()
}

func (w *htmlInjectWriter) CloseNotify() <-chan bool {
	if notifier, ok := w.underlying.(interface{ CloseNotify() <-chan bool }); ok {
		return notifier.CloseNotify()
	}
	return nil
}

var (
	_ http.ResponseWriter = (*htmlInjectWriter)(nil)
	_ http.Hijacker       = (*htmlInjectWriter)(nil)
	_ http.Flusher        = (*htmlInjectWriter)(nil)
)
