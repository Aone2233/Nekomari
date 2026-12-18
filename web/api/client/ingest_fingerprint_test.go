package client

import (
	"strings"
	"testing"

	v2 "github.com/Aone2233/nekomari/protocol/v2"
)

func TestTruncateFingerprintKeepsSixteenHexCharacters(t *testing.T) {
	full := strings.Repeat("ab", 32) // the 64-character digest the Agent used to send
	if got := truncateFingerprint(full); got != full[:16] {
		t.Fatalf("truncateFingerprint(64 hex) = %q, want %q", got, full[:16])
	}
	short := full[:16]
	if got := truncateFingerprint(short); got != short {
		t.Fatalf("truncateFingerprint must be idempotent: %q", got)
	}
	for _, value := range []string{"", "a", "epoch-a"} {
		if got := truncateFingerprint(value); got != value {
			t.Fatalf("truncateFingerprint(%q) = %q, want it unchanged", value, got)
		}
	}
}

// The rollout invariant: an Agent still sending the 64-character digest and the
// same Agent after upgrading describe the same boot and the same counter epoch,
// so the panel must not read the upgrade as a reboot or drop a traffic bucket.
func TestNormalizeReportFingerprintsMakesBothFormatsCompareEqual(t *testing.T) {
	full := strings.Repeat("c0ffee", 10) // 60 hex characters, older-but-shorter digest
	before := v2.Report{BootIDHash: full, CounterEpoch: full}
	after := v2.Report{BootIDHash: full[:fingerprintHexLength], CounterEpoch: full[:fingerprintHexLength]}

	normalizeReportFingerprints(&before)
	normalizeReportFingerprints(&after)

	if before.BootIDHash != after.BootIDHash {
		t.Fatalf("boot id hashes differ after normalisation: %q vs %q", before.BootIDHash, after.BootIDHash)
	}
	if before.CounterEpoch != after.CounterEpoch {
		t.Fatalf("counter epochs differ after normalisation: %q vs %q", before.CounterEpoch, after.CounterEpoch)
	}
	if len(before.BootIDHash) != fingerprintHexLength {
		t.Fatalf("normalised boot id hash is %d characters, want %d", len(before.BootIDHash), fingerprintHexLength)
	}
}
