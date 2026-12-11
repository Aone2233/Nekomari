package server

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestNormalizeHTTPProbeMethod(t *testing.T) {
	cases := map[string]string{
		"": "get", "get": "get", "GET": "get", " head ": "head",
		"range": "range", "Range": "range", "bogus": "get", "  ": "get",
	}
	for in, want := range cases {
		if got := normalizeHTTPProbeMethod(in); got != want {
			t.Fatalf("normalizeHTTPProbeMethod(%q) = %q, want %q", in, got, want)
		}
	}
}

// probeMethodFixture serves a fixed status for a given verb and records every
// request verb plus the Range header seen.
type probeMethodFixture struct {
	mu       sync.Mutex
	verbs    []string
	ranges   []string
	headCode int
	getCode  int
}

func (f *probeMethodFixture) record(r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verbs = append(f.verbs, r.Method)
	f.ranges = append(f.ranges, r.Header.Get("Range"))
}

func (f *probeMethodFixture) snapshot() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.verbs...), append([]string(nil), f.ranges...)
}

func startProbeMethodServer(t *testing.T, f *probeMethodFixture) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if r.Method == http.MethodHead {
			w.WriteHeader(f.headCode)
			return
		}
		w.WriteHeader(f.getCode)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func probeAgainst(t *testing.T, port, method string) httpProbeOutcome {
	t.Helper()
	resolve := func(string, string) (string, error) { return "127.0.0.1", nil }
	return httpProbeWithOptions("http://probe.invalid:"+port, 3*time.Second, "", true, "", method, resolve)
}

func TestHTTPProbeEmptyMethodKeepsLegacyGET(t *testing.T) {
	f := &probeMethodFixture{headCode: http.StatusOK, getCode: http.StatusOK}
	port := startProbeMethodServer(t, f)
	out := probeAgainst(t, port, "")
	if out.err != nil {
		t.Fatalf("unexpected error: %v", out.err)
	}
	verbs, _ := f.snapshot()
	if len(verbs) != 1 || verbs[0] != http.MethodGet {
		t.Fatalf("legacy probe must send exactly one GET, got %v", verbs)
	}
	if out.obs == nil || out.obs.Method != "get" || out.obs.Fallback {
		t.Fatalf("unexpected report: %+v", out.obs)
	}
}

func TestHTTPProbeHeadSendsHeadOnly(t *testing.T) {
	f := &probeMethodFixture{headCode: http.StatusOK, getCode: http.StatusOK}
	port := startProbeMethodServer(t, f)
	out := probeAgainst(t, port, "head")
	if out.err != nil {
		t.Fatalf("unexpected error: %v", out.err)
	}
	verbs, _ := f.snapshot()
	if len(verbs) != 1 || verbs[0] != http.MethodHead {
		t.Fatalf("head probe must send exactly one HEAD, got %v", verbs)
	}
	if out.obs.Method != "head" || out.obs.Fallback {
		t.Fatalf("unexpected report: %+v", out.obs)
	}
	if out.obs.StatusCode == nil || *out.obs.StatusCode != http.StatusOK {
		t.Fatalf("status not recorded: %+v", out.obs)
	}
}

func TestHTTPProbeHeadFallsBackOn405And501(t *testing.T) {
	for _, code := range []int{http.StatusMethodNotAllowed, http.StatusNotImplemented} {
		f := &probeMethodFixture{headCode: code, getCode: http.StatusOK}
		port := startProbeMethodServer(t, f)
		out := probeAgainst(t, port, "head")
		verbs, _ := f.snapshot()
		if len(verbs) != 2 || verbs[0] != http.MethodHead || verbs[1] != http.MethodGet {
			t.Fatalf("code %d: expected HEAD then GET, got %v", code, verbs)
		}
		if out.err != nil {
			t.Fatalf("code %d: fallback must still yield a value: %v", code, out.err)
		}
		if !out.obs.Fallback || out.obs.Method != "head" {
			t.Fatalf("code %d: fallback not reported: %+v", code, out.obs)
		}
		if out.obs.StatusCode == nil || *out.obs.StatusCode != http.StatusOK {
			t.Fatalf("code %d: fallback status not recorded: %+v", code, out.obs)
		}
	}
}

func TestHTTPProbeHeadDoesNotFallBackOn404(t *testing.T) {
	f := &probeMethodFixture{headCode: http.StatusNotFound, getCode: http.StatusOK}
	port := startProbeMethodServer(t, f)
	out := probeAgainst(t, port, "head")
	verbs, _ := f.snapshot()
	if len(verbs) != 1 || verbs[0] != http.MethodHead {
		t.Fatalf("404 must not trigger a fallback probe, got %v", verbs)
	}
	if out.obs.Fallback {
		t.Fatalf("404 must not be reported as a fallback: %+v", out.obs)
	}
	// status_aware is the mode where a 404 is "reachable but unavailable": no
	// error, Available=false. The fallback rule must not change that.
	if out.err != nil {
		t.Fatalf("status-aware 404 must not error: %v", out.err)
	}
	if out.obs.Available == nil || *out.obs.Available {
		t.Fatalf("status-aware 404 must be unavailable: %+v", out.obs)
	}
}

func TestHTTPProbeRangeSendsRangeHeader(t *testing.T) {
	f := &probeMethodFixture{headCode: http.StatusOK, getCode: http.StatusPartialContent}
	port := startProbeMethodServer(t, f)
	out := probeAgainst(t, port, "range")
	if out.err != nil {
		t.Fatalf("206 must count as success: %v", out.err)
	}
	verbs, ranges := f.snapshot()
	if len(verbs) != 1 || verbs[0] != http.MethodGet || ranges[0] != "bytes=0-0" {
		t.Fatalf("range probe must send GET with bytes=0-0, got verbs=%v ranges=%v", verbs, ranges)
	}
	if out.obs.Method != "range" || out.obs.StatusCode == nil || *out.obs.StatusCode != http.StatusPartialContent {
		t.Fatalf("unexpected report: %+v", out.obs)
	}
}

func TestHTTPProbeRangeAcceptsServerThatIgnoresRange(t *testing.T) {
	f := &probeMethodFixture{headCode: http.StatusOK, getCode: http.StatusOK}
	port := startProbeMethodServer(t, f)
	out := probeAgainst(t, port, "range")
	if out.err != nil {
		t.Fatalf("a server that ignores Range and answers 200 must stay a success: %v", out.err)
	}
	if out.obs.Method != "range" {
		t.Fatalf("unexpected report: %+v", out.obs)
	}
}

func TestHTTPProbeUnknownMethodFallsBackToGET(t *testing.T) {
	f := &probeMethodFixture{headCode: http.StatusOK, getCode: http.StatusOK}
	port := startProbeMethodServer(t, f)
	out := probeAgainst(t, port, "delete")
	verbs, _ := f.snapshot()
	if len(verbs) != 1 || verbs[0] != http.MethodGet {
		t.Fatalf("unknown method must degrade to GET, got %v", verbs)
	}
	if out.err != nil || out.obs.Method != "get" {
		t.Fatalf("unexpected outcome: %v %+v", out.err, out.obs)
	}
}
