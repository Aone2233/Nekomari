package jsonrpc

import "testing"

// G8: a newly created task is a single probe by default.
//
// v1.8.1 defaulted new tasks to three attempts so the panel could show a loss
// ratio. The ratio is still available, but it costs the target three responses
// per cycle, so it is opt-in: an omitted value must stay 1, and an explicit
// value must survive untouched.
func TestPingTaskDefaultProbeAttemptsIsOne(t *testing.T) {
	opts, err := pingTaskOptions(nil, nil, nil, "", "", "", "")
	if err != nil {
		t.Fatalf("default options: %v", err)
	}
	if opts.ProbeAttempts != 1 {
		t.Fatalf("default probe_attempts = %d, want 1 (single probe)", opts.ProbeAttempts)
	}
	three := 3
	opts, err = pingTaskOptions(&three, nil, nil, "", "", "", "")
	if err != nil {
		t.Fatalf("explicit 3 attempts: %v", err)
	}
	if opts.ProbeAttempts != 3 {
		t.Fatalf("explicit probe_attempts = %d, want 3", opts.ProbeAttempts)
	}
}
