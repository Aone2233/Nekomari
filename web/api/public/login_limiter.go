package public

import (
	"strings"
	"time"

	"github.com/Aone2233/nekomari/internal/attempts"
)

// Login throttling.
//
// Two token buckets bound how many passwords and 2FA codes can be tried:
//
//   - per source IP: burst 10, one token per 90s. Stops a single source from
//     grinding passwords.
//   - per account: burst 5, one token per 5 min. Slows a distributed attack on
//     one account. It is a bucket, not a lock — it refills — so the admin can
//     never be permanently locked out by someone else's guesses.
//
// An attempt takes a token of both before anything is checked, and only a wrong one
// loses them; package attempts has the details. A fully successful login also clears
// the account bucket; the IP bucket is deliberately left alone, so a valid login
// cannot launder throttling that other attempts earned.
//
// Keys are the source IP and the lowercased username, so an unknown username is
// throttled exactly like a real one and the response cannot be used to probe
// which accounts exist.
const (
	loginIPBurst         = 10.0
	loginIPRefillSeconds = 90.0

	loginAccountBurst      = 5.0
	loginAccountRefillSecs = 300.0
)

// loginAccountKey is the name an account has in the limiter, whichever way it signs in.
func loginAccountKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

var defaultLoginLimiter = newLoginLimiter()

// newLoginLimiter returns a limiter whose keys are an address and an account.
func newLoginLimiter() *attempts.Limiter {
	return attempts.New(
		attempts.Rule{Burst: loginIPBurst, Refill: loginIPRefillSeconds * time.Second},
		attempts.Rule{Burst: loginAccountBurst, Refill: loginAccountRefillSecs * time.Second, Forgive: true},
	)
}

// ReserveSensitivePasswordCheck starts an attempt at the password of an account that is
// already signed in.
//
// The 2FA re-enrollment endpoint asks the same question as login ("is this the
// account password?") for the same account, so it must spend the same budget: a
// stolen session must not turn re-enrollment into an unlimited password oracle
// that the login limiter cannot see.
func ReserveSensitivePasswordCheck(ip, username string) (*attempts.Attempt, time.Duration) {
	return defaultLoginLimiter.Reserve(ip, loginAccountKey(username))
}
