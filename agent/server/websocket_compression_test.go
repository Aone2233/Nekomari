package server

import "testing"

// newWSDialer is the only place the Agent offers permessage-deflate on a
// WebSocket. If the offer disappears the panel still works, but every report
// travels at its uncompressed size without any visible error.
func TestNewWSDialerOffersPerMessageDeflate(t *testing.T) {
	previous := flags.DisableCompression
	t.Cleanup(func() { flags.DisableCompression = previous })

	flags.DisableCompression = false
	if dialer := newWSDialer(); !dialer.EnableCompression {
		t.Fatal("newWSDialer does not offer permessage-deflate by default")
	}

	flags.DisableCompression = true
	if dialer := newWSDialer(); dialer.EnableCompression {
		t.Fatal("newWSDialer offers permessage-deflate with --disable-compression")
	}
}
