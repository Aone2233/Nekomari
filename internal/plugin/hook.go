package plugin

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Aone2233/nekomari/pkg/jsruntime"
	"github.com/Aone2233/nekomari/pkg/jsruntime/httpbody"
	"github.com/dop251/goja"
	"github.com/gorilla/websocket"
)

// hookKind identifies the HTTP hook phase.
type hookKind string

const (
	hookRequest  hookKind = "request"
	hookResponse hookKind = "response"
)

// hookEntry is one registered JavaScript hook.
type hookEntry struct {
	short     string
	kind      hookKind
	fn        goja.Callable
	host      *jsruntime.Host
	matcher   *hookMatcher // nil matches every request
	bodyLimit int64        // plugin-declared maxHTTPBodyBytes (0 = default)
	asyncNote sync.Once    // see watchHook
}

// hookMatcher optionally restricts a hook to matching requests. A nil
// matcher matches every request.
type hookMatcher struct {
	method string // optional HTTP method; "" matches any
	path   string // cleaned request path, lowercase
	prefix bool   // subtree match when the pattern ended with "*"
}

// parseHookMatcher parses a server.hook path filter: "POST /api/foo",
// "/api/foo" or "/api/foo/*". The optional leading HTTP method restricts the
// hook to one request method; a trailing "*" matches the path and its whole
// subtree; any other pattern is an exact path match.
func parseHookMatcher(pattern string) (*hookMatcher, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, errors.New("hook path must not be empty")
	}
	m := &hookMatcher{}
	if method, rest, ok := strings.Cut(pattern, " "); ok {
		method = strings.ToUpper(strings.TrimSpace(method))
		if isHTTPMethod(method) {
			m.method = method
			pattern = strings.TrimSpace(rest)
		}
	}
	if !strings.HasPrefix(pattern, "/") {
		return nil, fmt.Errorf("hook path %q must start with /", pattern)
	}
	if strings.HasSuffix(pattern, "*") {
		m.prefix = true
		pattern = strings.TrimSuffix(pattern, "*")
	}
	pattern = strings.TrimRight(pattern, "/")
	if pattern == "" {
		if m.prefix {
			return m, nil // "/*" matches every path
		}
		return nil, fmt.Errorf("hook path %q is invalid", pattern)
	}
	if !filepath.IsLocal(strings.TrimPrefix(pattern, "/")) {
		return nil, fmt.Errorf("hook path %q contains invalid segments", pattern)
	}
	m.path = strings.ToLower(pattern)
	return m, nil
}

// matchesPath reports whether a request path matches the filter. A nil
// matcher matches everything.
func (m *hookMatcher) matchesPath(path string) bool {
	if m == nil {
		return true
	}
	if path == "" {
		path = "/"
	}
	path = strings.ToLower(path)
	if m.prefix {
		return path == m.path || strings.HasPrefix(path, m.path+"/")
	}
	return path == m.path
}

// matches reports whether the request matches the filter. A nil matcher
// matches everything.
func (m *hookMatcher) matches(r *http.Request) bool {
	if m == nil {
		return true
	}
	if m.method != "" && r.Method != m.method {
		return false
	}
	return m.matchesPath(r.URL.Path)
}

// isHTTPMethod reports whether s is a known HTTP request method.
func isHTTPMethod(s string) bool {
	switch s {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return true
	default:
		return false
	}
}

// matches reports whether the hook applies to the request: no matcher, or a
// matching filter.
func (h *hookEntry) matches(r *http.Request) bool {
	return h.matcher == nil || h.matcher.matches(r)
}

// filterHooks drops the hooks whose matcher does not match the request.
func filterHooks(hooks []*hookEntry, r *http.Request) []*hookEntry {
	kept := hooks[:0]
	for _, hook := range hooks {
		if hook.matches(r) {
			kept = append(kept, hook)
		}
	}
	return kept
}

// maxHookBodyLimit returns the body read limit for the request hooks that
// will run: the largest plugin-declared maxHTTPBodyBytes, or the default
// when no hook declares a limit.
func maxHookBodyLimit(hooks []*hookEntry) int64 {
	var limit int64
	for _, hook := range hooks {
		if hook.bodyLimit > limit {
			limit = hook.bodyLimit
		}
	}
	if limit < 1 {
		return defaultMaxHTTPBodyBytes
	}
	return limit
}

// wrapHandler installs the hook chain around the application handler.
// Hooks with a path/method filter only run for matching requests; unfiltered
// requests skip both the hook chain and its body buffering.
//
// The panel's own WebSocket endpoints have the ws hooks instead, so that a request hook
// that fails does not cut off every agent.
func (m *Manager) wrapHandler(panel http.Handler) http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if front := m.front.Load(); front != nil {
			front.ServeHTTP(w, r)
		} else {
			panel.ServeHTTP(w, r)
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if opensPanelSocket(r) {
			panel.ServeHTTP(w, r)
			return
		}
		reqHooks := filterHooks(m.hooksOf(hookRequest), r)
		respHooks := filterHooks(m.hooksOf(hookResponse), r)
		if len(reqHooks) == 0 && len(respHooks) == 0 {
			next.ServeHTTP(w, r)
			return
		}

		req := r
		if len(reqHooks) > 0 {
			body, err := httpbody.ReadAll(r.Body, maxHookBodyLimit(reqHooks))
			if err != nil {
				http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
				return
			}
			// A copy, because the server goes on using the original, for one thing to
			// tell whether it is answering a HEAD request.
			req = r.Clone(r.Context())
			for _, hook := range reqHooks {
				body, err = m.runRequestHook(req, body, hook)
				if err != nil {
					m.logHookError(hook, err)
					http.Error(w, "plugin request hook failed", http.StatusInternalServerError)
					return
				}
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.ContentLength = int64(len(body))
		}

		if len(respHooks) == 0 {
			next.ServeHTTP(w, req)
			return
		}
		bw := newBufferedResponseWriter(w)
		next.ServeHTTP(bw, withoutPageValidators(req))
		if bw.wasHijacked() {
			return
		}
		for _, hook := range respHooks {
			if err := m.runResponseHook(req, bw, hook); err != nil {
				m.logHookError(hook, err)
			}
		}
		bw.flushTo(w)
	})
}

// opensPanelSocket reports whether r starts a WebSocket on an endpoint that accepts one.
// The headers alone prove nothing: any visitor can send them with any request, and a
// plugin may guard a page with a request hook. An endpoint that is missing here only
// gets its handshakes run through the request hooks.
func opensPanelSocket(r *http.Request) bool {
	if r.Method != http.MethodGet || !websocket.IsWebSocketUpgrade(r) {
		return false
	}
	switch path := r.URL.Path; path {
	case "/api/clients", "/api/clients/terminal", "/api/clients/v2/rpc", "/api/rpc2":
		return true
	default:
		client, isClient := strings.CutPrefix(path, "/api/admin/client/")
		client, isTerminal := strings.CutSuffix(client, "/terminal")
		return isClient && isTerminal && !strings.Contains(client, "/")
	}
}

// withoutPageValidators returns a request for a page without its cache validators. They
// belong to the page as the handler writes it, so a 304 would leave the browser with a
// copy from before a plugin was installed, changed or removed.
func withoutPageValidators(r *http.Request) *http.Request {
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		return r
	}
	r = r.Clone(r.Context())
	r.Header.Del("If-None-Match")
	r.Header.Del("If-Modified-Since")
	return r
}

// property returns a property of a script object, or nil when it is missing, undefined
// or null.
func property(obj *goja.Object, name string) goja.Value {
	value := obj.Get(name)
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	return value
}

// bodyProperty returns the body a hook left on its object. null empties it.
func bodyProperty(vm *goja.Runtime, obj *goja.Object, original []byte) []byte {
	value := obj.Get("body")
	if value == nil || goja.IsUndefined(value) {
		return original
	}
	if goja.IsNull(value) {
		return []byte{}
	}
	return append([]byte{}, contentBytes(vm, value)...)
}

// headersProperty returns the headers a hook left on its object.
func headersProperty(vm *goja.Runtime, obj *goja.Object, original http.Header) http.Header {
	var raw map[string]any
	if value := property(obj, "headers"); value == nil || vm.ExportTo(value, &raw) != nil {
		return original
	}
	return normalizeHeader(raw)
}

// runRequestHook runs one request hook on its plugin event loop, applies the
// JS-side modifications to the request, and returns the (possibly replaced)
// request body.
func (m *Manager) runRequestHook(r *http.Request, body []byte, h *hookEntry) ([]byte, error) {
	name := "plugin request hook " + h.short
	context := hookContext{remoteIP: m.clientIP(r), userAgent: r.UserAgent()}
	// The changes are collected here and applied below. A hook that runs out of time
	// keeps running, and must not touch a request that has moved on.
	next, nextBody := *r, body
	var hookErr error
	queued, timedOut := runHookTurn(h.host, h.host.Timeout(), func(vm *goja.Runtime) {
		hookErr = h.host.RunJob(vm, name, func() error {
			target := r.URL.RequestURI()
			req := requestObject(vm, r, body, context.object(vm))
			result, err := h.fn(goja.Undefined(), req)
			if err != nil {
				return err
			}
			m.watchHook(h, vm, result)
			if value := property(req, "method"); value != nil {
				if method := strings.ToUpper(strings.TrimSpace(value.String())); method != "" {
					next.Method = method
				}
			}
			// Only a changed URL is parsed, the way the server parses a request line. For
			// "//host/path" that differs from other URLs: it is all path.
			if value := property(req, "url"); value != nil && value.String() != target {
				raw := strings.TrimSpace(value.String())
				if parsed, err := url.ParseRequestURI(raw); err == nil {
					next.URL, next.RequestURI = parsed, raw
				}
			}
			next.Header = headersProperty(vm, req, r.Header)
			nextBody = bodyProperty(vm, req, body)
			return nil
		})
	})
	if !queued {
		return body, errors.New("plugin runtime is closed")
	}
	if timedOut {
		return body, errors.New("plugin request hook timed out")
	}
	if hookErr != nil {
		return body, hookErr
	}
	r.Method, r.URL, r.RequestURI, r.Header = next.Method, next.URL, next.RequestURI, next.Header
	return nextBody, nil
}

// runResponseHook runs one response hook on its plugin event loop and applies
// the JS-side modifications to the captured response.
func (m *Manager) runResponseHook(r *http.Request, bw *bufferedResponseWriter, h *hookEntry) error {
	name := "plugin response hook " + h.short
	context := hookContext{remoteIP: m.clientIP(r), userAgent: r.UserAgent()}
	status, header, body := bw.status(), bw.Header().Clone(), bw.bodyBytes()
	// The script gets readable text. If it leaves that alone, the client gets the
	// original bytes.
	readable, ok := decodeBody(header, body, bw.limit)
	if !ok {
		readable = body
	}
	nextStatus, nextHeader, nextBody := status, header, readable
	var hookErr error
	queued, timedOut := runHookTurn(h.host, h.host.Timeout(), func(vm *goja.Runtime) {
		hookErr = h.host.RunJob(vm, name, func() error {
			res := hookResponseObject(vm, status, header, readable)
			result, err := h.fn(goja.Undefined(), requestObject(vm, r, nil, context.object(vm)), res)
			if err != nil {
				return err
			}
			m.watchHook(h, vm, result)
			nextStatus = statusProperty(res, status)
			nextHeader = headersProperty(vm, res, header)
			nextBody = bodyProperty(vm, res, readable)
			return nil
		})
	})
	if !queued {
		return errors.New("plugin runtime is closed")
	}
	if timedOut {
		return errors.New("plugin response hook timed out")
	}
	if bw.passedThrough() {
		m.logLine(h.short, fmt.Sprintf("response exceeded the %d-byte hook buffer limit and was sent to the client unmodified", maxHookBufferBytes))
	}
	if hookErr != nil {
		return hookErr
	}
	if bytes.Equal(nextBody, readable) {
		nextBody = body
	} else {
		dropBodyHeaders(nextHeader, header)
	}
	bw.apply(nextStatus, nextHeader, nextBody)
	return nil
}

// dropBodyHeaders removes what the headers still say about a body that was replaced. A
// stale Content-Length truncates or hangs the client, and a stale ETag keeps the
// replaced body in caches after the plugin is gone. Go computes the length again.
func dropBodyHeaders(header, original http.Header) {
	header.Del("Content-Length")
	for _, name := range []string{"Content-Encoding", "ETag", "Last-Modified", "Accept-Ranges"} {
		if header.Get(name) == original.Get(name) {
			header.Del(name)
		}
	}
}

// decodeBody returns the text of a response body, or false when the host cannot undo
// its encoding within limit bytes.
func decodeBody(header http.Header, body []byte, limit int) ([]byte, bool) {
	switch strings.ToLower(header.Get("Content-Encoding")) {
	case "", "identity":
		return body, true
	case "gzip":
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, false
		}
		text, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
		return text, err == nil && len(text) <= limit
	default:
		return nil, false
	}
}

// watchHook logs the failure of an async hook, and once per hook that it was still
// running when the panel moved on. Nothing waits for it, so what it changes or returns
// after its first real await has no effect, which would otherwise go unnoticed.
func (m *Manager) watchHook(h *hookEntry, vm *goja.Runtime, result goja.Value) {
	if m.watchPromise(h.host, vm, h.short, string(h.kind)+" hook", result) {
		return
	}
	h.asyncNote.Do(func() {
		m.logLine(h.short, string(h.kind)+" hook is async: what it changes or returns after waiting for a promise is ignored")
	})
}

// runHookTurn queues one hook callback on the plugin event loop and waits for it. It
// reports whether the job was queued and whether the wait timed out. A callback that is
// running at that point goes on; one that did not start yet is dropped, so a plugin that
// is slower than its traffic does not pile up work whose result nobody uses.
func runHookTurn(host *jsruntime.Host, timeout time.Duration, job func(vm *goja.Runtime)) (queued, timedOut bool) {
	var abandoned atomic.Bool
	queued, timedOut = runLateHookTurn(host, timeout, func(vm *goja.Runtime) {
		if !abandoned.Load() {
			job(vm)
		}
	})
	abandoned.Store(timedOut)
	return queued, timedOut
}

// runLateHookTurn is runHookTurn for a callback that must run even when it is late.
func runLateHookTurn(host *jsruntime.Host, timeout time.Duration, job func(vm *goja.Runtime)) (queued, timedOut bool) {
	done := make(chan struct{})
	if !host.RunOnLoop(func(vm *goja.Runtime) {
		defer close(done)
		job(vm)
	}) {
		return false, false
	}
	return true, waitHookTurn(done, timeout, newHookTimer)
}

// waitHookTurn waits for done or for the timeout, reporting whether the
// timeout won. The timer is stopped on both paths: a hook that returns
// immediately must not leave a timer behind to fire later, because this runs
// once per hooked HTTP request (and the default budget is 30 s).
//
// The timer factory is a parameter so tests can assert the stop without
// depending on Go's runtime timer internals.
func waitHookTurn(done <-chan struct{}, timeout time.Duration, newTimer func(time.Duration) hookTimer) (timedOut bool) {
	timer := newTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return false
	case <-timer.C():
		return true
	}
}

// hookTimer is the minimal timer surface waitHookTurn needs: the timeout
// channel and Stop. newHookTimer wraps time.NewTimer in production.
type hookTimer interface {
	C() <-chan time.Time
	Stop()
}

type systemHookTimer struct {
	timer *time.Timer
}

func (t systemHookTimer) C() <-chan time.Time { return t.timer.C }
func (t systemHookTimer) Stop()               { t.timer.Stop() }

// newHookTimer is the production timer source; tests replace it to observe the
// Stop call. A stopped timer is what keeps a fast hook from pinning one timer
// per request until the budget expires.
var newHookTimer = func(d time.Duration) hookTimer {
	return systemHookTimer{timer: time.NewTimer(d)}
}

func (m *Manager) logHookError(h *hookEntry, err error) {
	m.logLine(h.short, "hook error: "+err.Error())
}

// requestObject builds the mutable JS request object.
func requestObject(vm *goja.Runtime, r *http.Request, body []byte, context *goja.Object) *goja.Object {
	req := vm.NewObject()
	_ = req.Set("method", r.Method)
	_ = req.Set("url", r.URL.RequestURI())
	_ = req.Set("headers", headerToMap(r.Header))
	query := make(map[string]string)
	for name, values := range r.URL.Query() {
		query[name] = strings.Join(values, ",")
	}
	_ = req.Set("query", query)
	_ = req.Set("body", string(body))
	_ = req.Set("context", context)
	return req
}

// hookResponseObject builds the mutable JS response object from the captured
// response.
func hookResponseObject(vm *goja.Runtime, status int, header http.Header, body []byte) *goja.Object {
	res := vm.NewObject()
	_ = res.Set("statusCode", status)
	_ = res.Set("statusMessage", "")
	_ = res.Set("headers", headerToMap(header))
	_ = res.Set("body", string(body))
	return res
}

func normalizeHeader(raw map[string]any) http.Header {
	header := make(http.Header, len(raw))
	for name, value := range raw {
		switch values := value.(type) {
		case string:
			header.Set(name, values)
		case []any:
			for _, item := range values {
				header.Add(name, fmt.Sprint(item))
			}
		case []string:
			for _, item := range values {
				header.Add(name, item)
			}
		default:
			header.Set(name, fmt.Sprint(value))
		}
	}
	return header
}

func headerToMap(header http.Header) map[string]any {
	out := make(map[string]any, len(header))
	for name, values := range header {
		if len(values) == 1 {
			out[strings.ToLower(name)] = values[0]
		} else {
			out[strings.ToLower(name)] = values
		}
	}
	return out
}

// isUpgradeRequest reports whether r is a genuine protocol-upgrade request:
// both Connection: upgrade and an Upgrade header must be present (RFC 9110 §7.8).
func isUpgradeRequest(r *http.Request) bool {
	if r.Header.Get("Upgrade") == "" {
		return false
	}
	for _, token := range strings.Split(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}

// bufferedResponseWriter captures status/headers/body so response hooks can
// modify them before the real writer receives the final bytes.
//
// Streaming responses (SSE / MJPEG / chunked feeds) must not be buffered:
// their handlers never return, so buffering would hold the client empty
// forever and grow memory without bound. The first Flush() switches the
// writer to passthrough mode: buffered status/headers/body are forwarded to
// the real writer immediately, every later Write/WriteHeader goes straight
// through, and the response hooks can no longer rewrite the stream.
type bufferedResponseWriter struct {
	mu          sync.Mutex
	header      http.Header
	statusCode  int
	body        bytes.Buffer
	wroteHeader bool
	streaming   bool // switched to passthrough after the first Flush()
	forwarded   bool // status/headers already sent to the underlying writer
	hijacked    bool
	limit       int  // maximum buffered body bytes before passthrough
	passthrough bool // buffering abandoned because the body exceeded limit
	underlying  http.ResponseWriter
}

func newBufferedResponseWriter(w http.ResponseWriter) *bufferedResponseWriter {
	return &bufferedResponseWriter{header: make(http.Header), limit: maxHookBufferBytes, underlying: w}
}

func (b *bufferedResponseWriter) passedThrough() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.passthrough
}

func (b *bufferedResponseWriter) wasHijacked() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hijacked
}

func (b *bufferedResponseWriter) Header() http.Header { return b.header }

// Unwrap lets http.ResponseController reach the connection's deadlines.
func (b *bufferedResponseWriter) Unwrap() http.ResponseWriter { return b.underlying }

func (b *bufferedResponseWriter) WriteHeader(code int) {
	b.mu.Lock()
	if b.streaming {
		if b.forwarded || b.hijacked {
			b.mu.Unlock()
			return
		}
		b.forwarded = true
		status, header := code, b.header.Clone()
		b.mu.Unlock()
		b.writeThrough(status, header)
		return
	}
	if !b.wroteHeader {
		b.statusCode = code
		b.wroteHeader = true
	}
	b.mu.Unlock()
}

func (b *bufferedResponseWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	if b.streaming {
		b.mu.Unlock()
		return b.underlying.Write(p)
	}
	if !b.wroteHeader {
		b.statusCode = http.StatusOK
		b.wroteHeader = true
	}
	if b.body.Len()+len(p) > b.limit {
		// Response is too large to rewrite: switch to passthrough mode and
		// forward status/headers and the buffered body to the real writer
		// immediately. Response hooks can no longer modify this response.
		status, header, buffered := b.statusCode, b.header.Clone(), b.body.Bytes()
		b.streaming = true
		b.forwarded = true
		b.passthrough = true
		b.mu.Unlock()
		b.writeThrough(status, header)
		_, _ = b.underlying.Write(buffered)
		_, _ = b.underlying.Write(p)
		return len(p), nil
	}
	_, err := b.body.Write(p)
	b.mu.Unlock()
	return len(p), err
}

func (b *bufferedResponseWriter) status() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.statusLocked()
}

func (b *bufferedResponseWriter) statusLocked() int {
	if !b.wroteHeader {
		return http.StatusOK
	}
	return b.statusCode
}

func (b *bufferedResponseWriter) bodyBytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.body.Bytes()...)
}

func (b *bufferedResponseWriter) apply(status int, header http.Header, body []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streaming {
		return // already streamed to the client; hooks cannot rewrite it
	}
	b.statusCode = status
	b.wroteHeader = true
	b.header = header
	b.body.Reset()
	_, _ = b.body.Write(body)
}

func (b *bufferedResponseWriter) flushTo(w http.ResponseWriter) {
	b.mu.Lock()
	if b.streaming || b.hijacked {
		b.mu.Unlock()
		return // passthrough already forwarded everything
	}
	status, body, header := b.statusLocked(), append([]byte(nil), b.body.Bytes()...), b.header.Clone()
	b.mu.Unlock()
	for name, values := range header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (b *bufferedResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	b.mu.Lock()
	b.hijacked = true
	b.mu.Unlock()
	hijacker, ok := b.underlying.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("plugin response buffer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (b *bufferedResponseWriter) Flush() {
	b.mu.Lock()
	if !b.streaming {
		// First Flush: switch to passthrough mode and forward the buffered
		// response to the real writer immediately.
		b.streaming = true
		b.forwarded = true
		status, body, header := b.statusLocked(), append([]byte(nil), b.body.Bytes()...), b.header.Clone()
		b.mu.Unlock()
		b.writeThrough(status, header)
		_, _ = b.underlying.Write(body)
	} else {
		b.mu.Unlock()
	}
	if flusher, ok := b.underlying.(http.Flusher); ok {
		flusher.Flush()
	}
}

// writeThrough forwards status and headers to the underlying writer once.
func (b *bufferedResponseWriter) writeThrough(status int, header http.Header) {
	for name, values := range header {
		for _, value := range values {
			b.underlying.Header().Add(name, value)
		}
	}
	b.underlying.WriteHeader(status)
}

func (b *bufferedResponseWriter) CloseNotify() <-chan bool {
	if notifier, ok := b.underlying.(interface{ CloseNotify() <-chan bool }); ok {
		return notifier.CloseNotify()
	}
	return nil
}

var (
	_ http.ResponseWriter = (*bufferedResponseWriter)(nil)
	_ http.Hijacker       = (*bufferedResponseWriter)(nil)
	_ http.Flusher        = (*bufferedResponseWriter)(nil)
)
