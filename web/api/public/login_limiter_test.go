package public

import (
	"strconv"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/internal/attempts"
)

// These tests are about the limits of the login form. How attempts are counted, those that
// overlap included, is tested in internal/attempts.

// wrongLogin makes one wrong attempt, which the limit must still allow.
func wrongLogin(t *testing.T, limiter *attempts.Limiter, ip, account string, now time.Time) {
	t.Helper()
	attempt, retryAfter, _ := limiter.Try(now, ip, account)
	if attempt == nil {
		t.Fatalf("%s from %s has to wait %v", account, ip, retryAfter)
	}
	attempt.Fail()
}

// throttled reports whether the limit has been reached, and for how long.
func throttled(limiter *attempts.Limiter, ip, account string, now time.Time) (bool, time.Duration) {
	attempt, retryAfter, ended := limiter.Try(now, ip, account)
	if attempt != nil {
		attempt.Refund()
	}
	return attempt == nil && ended == nil, retryAfter
}

// requireWholeLimit checks that an address and an account still have all their tries.
func requireWholeLimit(t *testing.T, ip, account string) {
	t.Helper()
	now := time.Now()
	for i := range int(loginIPBurst) {
		key := account
		if i >= int(loginAccountBurst) {
			key = "whole-limit-" + strconv.Itoa(i)
		}
		attempt, retryAfter, _ := defaultLoginLimiter.Try(now, ip, key)
		if attempt == nil {
			t.Fatalf("only %d tries are left to %s from %s (retry-after %v)", i, key, ip, retryAfter)
		}
		defer attempt.Refund()
	}
}

// TestLoginLimiterThrottlesAccountAfterBurst pins the account bucket: the same
// account gets loginAccountBurst attempts, then is throttled until the bucket
// refills. It is a bucket, not a lock, so it recovers on its own.
func TestLoginLimiterThrottlesAccountAfterBurst(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	ip, account := "203.0.113.9", "admin"

	for range int(loginAccountBurst) {
		wrongLogin(t, limiter, ip, account, now)
	}

	refused, retry := throttled(limiter, ip, account, now)
	if !refused {
		t.Fatal("an attempt after the account burst should be throttled")
	}
	if retry < 250*time.Second || retry > 300*time.Second {
		t.Fatalf("retry-after = %v, want about 300s", retry)
	}

	if refused, _ := throttled(limiter, ip, account, time.Now().Add(loginAccountRefillSecs*time.Second)); refused {
		t.Fatal("an attempt should be allowed once the account bucket refills")
	}
}

// TestLoginLimiterThrottlesIPAcrossAccounts pins the IP bucket: attempts spread
// across many usernames still drain one source, so a single host cannot grind.
func TestLoginLimiterThrottlesIPAcrossAccounts(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	ip := "203.0.113.9"

	for i := range int(loginIPBurst) {
		wrongLogin(t, limiter, ip, "user"+strconv.Itoa(i), now)
	}

	refused, retry := throttled(limiter, ip, "fresh-account", now)
	if !refused {
		t.Fatal("a new account from a drained IP should be throttled")
	}
	if retry < 75*time.Second || retry > 90*time.Second {
		t.Fatalf("retry-after = %v, want about 90s", retry)
	}
}

// TestLoginLimiterAccountBucketCoversDistributedAttack pins the reason the
// account bucket exists: many different source IPs on one account still hit a
// shared limit.
func TestLoginLimiterAccountBucketCoversDistributedAttack(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	account := "admin"

	for i := range int(loginAccountBurst) {
		wrongLogin(t, limiter, "198.51.100."+strconv.Itoa(i), account, now)
	}

	if refused, _ := throttled(limiter, "192.0.2.200", account, now); !refused {
		t.Fatal("a fresh IP should still be blocked by the account bucket")
	}
}

// TestLoginLimiterSuccessClearsAccount: a fully successful login clears the
// account's failures, so a legitimate user who mistyped is not penalised. It does not
// clear those of the address, or a valid login could launder them.
func TestLoginLimiterSuccessClearsAccount(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	ip, account := "203.0.113.9", "admin"

	for range int(loginAccountBurst) {
		wrongLogin(t, limiter, ip, account, now)
	}
	if allowed, _ := limiter.Allow(now, ip, account); allowed {
		t.Fatal("the account should be throttled before a success")
	}

	limiter.Forgive(ip, account)

	if allowed, _ := limiter.Allow(now, ip, account); !allowed {
		t.Fatal("a successful login should clear the account bucket")
	}
	for i := range int(loginIPBurst - loginAccountBurst) {
		wrongLogin(t, limiter, ip, "user"+strconv.Itoa(i), now)
	}
	if refused, _ := throttled(limiter, ip, "fresh-account", now); !refused {
		t.Fatal("a successful login cleared the bucket of its address")
	}
}

// TestSensitivePasswordCheckSharesLoginBuckets: the 2FA re-enrollment step-up asks
// the same question as login for the same account, so it must spend the same
// budget. A separate bucket would have made re-enrollment a password oracle the
// login limiter cannot see.
func TestSensitivePasswordCheckSharesLoginBuckets(t *testing.T) {
	isolateLoginLimiter(t)
	ip, now := "203.0.113.9", time.Now()
	for range int(loginAccountBurst) {
		attempt, _ := ReserveSensitivePasswordCheck(ip, "Admin")
		if attempt == nil {
			t.Fatal("step-up check refused within the limit")
		}
		attempt.Fail()
	}
	if refused, _ := throttled(defaultLoginLimiter, ip, loginAccountKey("admin"), now); !refused {
		t.Fatal("login ignored the passwords that the step-up check tried")
	}
	if attempt, retryAfter := ReserveSensitivePasswordCheck(ip, "Admin"); attempt != nil || retryAfter <= 0 {
		t.Fatal("step-up check ignored the account bucket that login shares")
	}
	defaultLoginLimiter.Forgive(ip, loginAccountKey("admin"))
	attempt, _ := ReserveSensitivePasswordCheck(ip, "Admin")
	if attempt == nil {
		t.Fatal("a correct password should clear the shared account bucket")
	}
	attempt.Refund()
}
