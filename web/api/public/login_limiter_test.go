package public

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

// wrongLogin makes one wrong attempt, which the limit must still allow.
func wrongLogin(t *testing.T, limiter *loginLimiter, ip, account string, now time.Time) {
	t.Helper()
	attempt, retryAfter, _ := limiter.tryReserve(ip, account, now)
	if attempt == nil {
		t.Fatalf("%s from %s has to wait %v", account, ip, retryAfter)
	}
	attempt.Fail()
}

// throttled reports whether the limit has been reached, and for how long.
func throttled(limiter *loginLimiter, ip, account string, now time.Time) (bool, time.Duration) {
	attempt, retryAfter, ended := limiter.tryReserve(ip, account, now)
	if attempt != nil {
		attempt.Refund()
	}
	return attempt == nil && ended == nil, retryAfter
}

// floodIP gives every i an address of its own.
func floodIP(i int) string { return "10.0." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256) }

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

	if refused, _ := throttled(limiter, ip, "fresh-account", now); !refused {
		t.Fatal("a new account from a drained IP should be throttled")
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

// TestLoginLimiterResetClearsAccount: a fully successful login clears the
// account's failures, so a legitimate user who mistyped is not penalised.
func TestLoginLimiterResetClearsAccount(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	ip, account := "203.0.113.9", "admin"

	for range int(loginAccountBurst) {
		wrongLogin(t, limiter, ip, account, now)
	}
	if allowed, _ := limiter.Allow(ip, account, now); allowed {
		t.Fatal("the account should be throttled before Reset")
	}

	limiter.Reset(account)

	if allowed, _ := limiter.Allow(ip, account, now); !allowed {
		t.Fatal("a successful login should clear the account bucket")
	}
}

// TestLoginLimiterStaysBounded: a flood of distinct keys must not grow memory
// without limit.
//
// Each attempt has an address and an account of its own. Otherwise the limit would
// refuse most of them, and a refused attempt adds nothing.
func TestLoginLimiterStaysBounded(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()

	for i := range loginLimiterMaxEntries + 100 {
		wrongLogin(t, limiter, floodIP(i), "flood"+strconv.Itoa(i), now)
	}

	if len(limiter.ips) != loginLimiterMaxEntries || len(limiter.accounts) != loginLimiterMaxEntries {
		t.Fatalf("the maps hold %d addresses and %d accounts, want %d", len(limiter.ips), len(limiter.accounts), loginLimiterMaxEntries)
	}
}

// TestLoginLimiterDeniedAttemptsDoNotCreateBuckets: an attempt that is denied, or
// has to wait for others first, must not add entries to the maps.
//
// It used to. Both keys were looked up through the creating accessor, so a
// request already denied by the IP bucket still inserted an account bucket — and
// the account map is bounded, which is what made the lockout below reachable.
func TestLoginLimiterDeniedAttemptsDoNotCreateBuckets(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	ip := "203.0.113.9"
	for i := range int(loginIPBurst) - 1 {
		wrongLogin(t, limiter, ip, "user"+strconv.Itoa(i), now)
	}
	last, _, _ := limiter.tryReserve(ip, "last", now)

	for i := range 1000 {
		if attempt, _, ended := limiter.tryReserve(ip, "waits"+strconv.Itoa(i), now); attempt != nil || ended == nil {
			t.Fatal("an attempt did not wait for the one that holds the last token")
		}
	}
	last.Fail()
	for i := range 1000 {
		if attempt, _, ended := limiter.tryReserve(ip, "denied"+strconv.Itoa(i), now); attempt != nil || ended != nil {
			t.Fatal("an attempt from a drained address was not refused")
		}
		limiter.Allow(ip, "asks"+strconv.Itoa(i), now)
	}

	if len(limiter.accounts) != int(loginIPBurst) || len(limiter.ips) != 1 {
		t.Fatalf("%d account and %d IP buckets after %v attempts from one address", len(limiter.accounts), len(limiter.ips), loginIPBurst)
	}
}

// TestLoginLimiterFullAccountMapDoesNotLockOutNewAccount is the regression test
// for the lockout: ~4096 cheap requests carrying distinct usernames must not be
// able to lock the only admin out.
//
// The old full-map branch returned a zero-token bucket that was never stored, so
// it never refilled: every account absent from the map got 429 with a full
// Retry-After for as long as the attacker kept the map topped up. Recovery was a
// process restart. A bucket that does not exist means "no failures recorded", so
// an unknown account must be allowed.
func TestLoginLimiterFullAccountMapDoesNotLockOutNewAccount(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()

	for i := range loginLimiterMaxEntries {
		wrongLogin(t, limiter, floodIP(i), "flood"+strconv.Itoa(i), now)
	}
	if len(limiter.accounts) < loginLimiterMaxEntries {
		t.Fatalf("expected the account map to be full, got %d entries", len(limiter.accounts))
	}

	for i := range int(loginAccountBurst) {
		if refused, retry := throttled(limiter, "203.0.113.9", "admin", now); refused {
			t.Fatalf("the admin was locked out by a full account map after %d attempts (retry-after %v)", i, retry)
		}
		wrongLogin(t, limiter, "203.0.113.9", "admin", now)
	}
	if refused, _ := throttled(limiter, "203.0.113.9", "admin", now); !refused {
		t.Fatal("a full account map lifted the limit")
	}
}

// TestLoginLimiterFullMapEvictsOldest: a full map makes room by dropping the entry
// seen longest ago, so a flood costs the attacker its own oldest entries rather
// than locking everyone else out.
func TestLoginLimiterFullMapEvictsOldest(t *testing.T) {
	// The clock of a bubble gives every entry an age of its own. The real one moves in steps
	// on Windows, and of entries that are equally old any may go.
	synctest.Test(t, func(t *testing.T) {
		limiter := newLoginLimiter()
		// One more than the map holds, and all within the TTL: what goes is evicted.
		for i := range loginLimiterMaxEntries + 1 {
			wrongLogin(t, limiter, floodIP(i), "flood"+strconv.Itoa(i), time.Now())
			time.Sleep(time.Millisecond)
		}
		if _, ok := limiter.accounts["flood0"]; ok {
			t.Error("the oldest account bucket should have been evicted to make room")
		}
		for _, i := range []int{1, loginLimiterMaxEntries} {
			if _, ok := limiter.accounts["flood"+strconv.Itoa(i)]; !ok {
				t.Errorf("account bucket %d should still be present", i)
			}
		}
	})
}

// TestLoginLimiterExpiresIdleEntries: entries are cleaned up after the TTL, so a
// long-running panel does not accumulate them.
func TestLoginLimiterExpiresIdleEntries(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	wrongLogin(t, limiter, "203.0.113.9", "admin", now)

	later := now.Add(loginLimiterEntryTTL + loginLimiterCleanupInterval)
	wrongLogin(t, limiter, "192.0.2.1", "other", later)

	if len(limiter.ips) != 1 || len(limiter.accounts) != 1 {
		t.Fatalf("%d addresses and %d accounts are kept, want only the latest", len(limiter.ips), len(limiter.accounts))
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
	defaultLoginLimiter.Reset(loginAccountKey("admin"))
	attempt, _ := ReserveSensitivePasswordCheck(ip, "Admin")
	if attempt == nil {
		t.Fatal("a correct password should clear the shared account bucket")
	}
	attempt.Refund()
}

// The tests below are about attempts that overlap. In a synctest bubble the clock only
// moves while everyone waits, so they can tell an answer that came at once from one that
// came after a wait.

type reservation struct {
	attempt    *LoginAttempt
	retryAfter time.Duration
	waited     time.Duration
}

// reserveTogether asks for n attempts at the same moment. When it returns, each of them
// has its answer or waits for one.
func reserveTogether(t *testing.T, limiter *loginLimiter, n int, ip, account func(i int) string) <-chan reservation {
	// A bubble must not end while somebody waits in it, not even after a failure.
	t.Cleanup(func() { time.Sleep(loginOutcomeWait) })
	answers := make(chan reservation, n)
	asked := time.Now()
	for i := range n {
		go func() {
			attempt, retryAfter := limiter.Reserve(ip(i), account(i))
			answers <- reservation{attempt, retryAfter, time.Since(asked)}
		}()
	}
	synctest.Wait()
	return answers
}

func same(value string) func(int) string { return func(int) string { return value } }

func each(prefix string) func(int) string {
	return func(i int) string { return prefix + strconv.Itoa(i) }
}

// overlaps are the ways in which attempts can share a bucket, with the limit of each.
var overlaps = []struct {
	name        string
	ip, account func(int) string
	limit       int
	refill      time.Duration
}{
	{"one account from one address", same("203.0.113.9"), same("admin"), int(loginAccountBurst), loginAccountRefillSecs * time.Second},
	{"one account from many addresses", each("198.51.100."), same("admin"), int(loginAccountBurst), loginAccountRefillSecs * time.Second},
	{"many accounts from one address", same("203.0.113.9"), each("user"), int(loginIPBurst), loginIPRefillSeconds * time.Second},
}

// However many attempts arrive together, only as many as the limit allows are ever under
// way, and once those have failed nobody takes their place.
func TestLoginLimiterCountsAttemptsUnderWay(t *testing.T) {
	for _, tc := range overlaps {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				answers := reserveTogether(t, newLoginLimiter(), burstSize, tc.ip, tc.account)
				if len(answers) != tc.limit {
					t.Fatalf("%d attempts are under way at once, want %d", len(answers), tc.limit)
				}
				for range tc.limit {
					answer := <-answers
					if answer.attempt == nil {
						t.Fatal("an attempt within the limit was refused")
					}
					time.Sleep(time.Second / 10)
					answer.attempt.Fail()
				}
				synctest.Wait()
				if len(answers) != burstSize-tc.limit {
					t.Fatalf("%d attempts have an answer after the last failure, want all %d", len(answers), burstSize-tc.limit)
				}
				for range burstSize - tc.limit {
					answer := <-answers
					if answer.attempt != nil {
						t.Fatal("an attempt over the limit was allowed")
					}
					if answer.retryAfter <= tc.refill-loginOutcomeWait || answer.retryAfter > tc.refill {
						t.Fatalf("retry-after = %v, want about %v", answer.retryAfter, tc.refill)
					}
				}
			})
		})
	}
}

// An attempt that turns out right, or was not judged, makes room for one that waits.
func TestLoginLimiterLetsWaitingAttemptsIn(t *testing.T) {
	for _, outcome := range []struct {
		name string
		end  func(*LoginAttempt)
	}{{"right", (*LoginAttempt).Succeed}, {"not judged", (*LoginAttempt).Refund}} {
		for _, tc := range overlaps {
			t.Run(outcome.name+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					limiter := newLoginLimiter()
					answers := reserveTogether(t, limiter, burstSize, tc.ip, tc.account)
					for left := burstSize; left > 0; left-- {
						if len(answers) != min(left, tc.limit) {
							t.Fatalf("%d of the last %d attempts are under way, want %d", len(answers), left, min(left, tc.limit))
						}
						answer := <-answers
						if answer.attempt == nil || answer.waited != 0 {
							t.Fatalf("attempt %d got %+v", burstSize-left+1, answer)
						}
						outcome.end(answer.attempt)
						synctest.Wait()
					}
					requireFullBuckets(t, limiter)
				})
			})
		}
	}
}

func requireFullBuckets(t *testing.T, limiter *loginLimiter) {
	t.Helper()
	for key, bucket := range limiter.ips {
		if bucket.tokens != loginIPBurst || bucket.held != 0 || bucket.ended != nil {
			t.Fatalf("address %s has %+v", key, bucket)
		}
	}
	for key, bucket := range limiter.accounts {
		if bucket.tokens != loginAccountBurst || bucket.held != 0 || bucket.ended != nil {
			t.Fatalf("account %s has %+v", key, bucket)
		}
	}
}

// The wait has an end, costs nothing, and does not concern anyone else.
func TestLoginLimiterStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := newLoginLimiter()
		answers := reserveTogether(t, limiter, int(loginAccountBurst)+1, same("203.0.113.9"), same("admin"))
		var underWay []*LoginAttempt
		for range int(loginAccountBurst) {
			underWay = append(underWay, (<-answers).attempt)
		}

		if attempt, _ := limiter.Reserve("192.0.2.1", "other"); attempt == nil {
			t.Fatal("another account had to wait")
		} else {
			attempt.Refund()
		}
		if last := <-answers; last.attempt != nil || last.waited != loginOutcomeWait || last.retryAfter != loginOutcomeWait {
			t.Fatalf("the attempt over the limit got %+v, want a refusal after %v", last, loginOutcomeWait)
		}

		for _, attempt := range underWay {
			attempt.Refund()
		}
		requireFullBuckets(t, limiter)
	})
}

// A login that succeeds forgives earlier failures, but not an attempt that is still under
// way: that one may be somebody else's guess.
func TestLoginLimiterSuccessKeepsAttemptsUnderWay(t *testing.T) {
	ip, account, now := "203.0.113.9", "admin", time.Now()
	for name, succeed := range map[string]func(*loginLimiter, *LoginAttempt){
		"password": func(_ *loginLimiter, attempt *LoginAttempt) { attempt.Succeed() },
		"provider": func(limiter *loginLimiter, attempt *LoginAttempt) {
			attempt.Refund()
			limiter.Reset(account)
		},
	} {
		t.Run(name, func(t *testing.T) {
			limiter := newLoginLimiter()
			wrongLogin(t, limiter, ip, account, now)
			var underWay []*LoginAttempt
			for range int(loginAccountBurst) - 1 {
				attempt, _, _ := limiter.tryReserve(ip, account, now)
				underWay = append(underWay, attempt)
			}
			succeed(limiter, underWay[0])
			for _, attempt := range underWay[1:] {
				attempt.Fail()
			}
			for range int(loginAccountBurst) - len(underWay[1:]) {
				wrongLogin(t, limiter, ip, account, now)
			}
			if refused, _ := throttled(limiter, ip, account, now); !refused {
				t.Fatal("a success forgave attempts that were still under way")
			}
		})
	}
}

// A full bucket cannot save up the time that an attempt takes.
func TestLoginLimiterDoesNotRefillAFullBucket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := newLoginLimiter()
		ip, account := "203.0.113.9", "admin"
		for _, end := range []func(*LoginAttempt){(*LoginAttempt).Succeed, (*LoginAttempt).Fail} {
			attempt, _ := limiter.Reserve(ip, account)
			time.Sleep(3 * time.Second)
			end(attempt)
		}
		for range int(loginAccountBurst) - 1 {
			wrongLogin(t, limiter, ip, account, time.Now())
		}
		if _, retryAfter := throttled(limiter, ip, account, time.Now()); retryAfter != loginAccountRefillSecs*time.Second {
			t.Fatalf("retry-after = %v, want the full %v seconds", retryAfter, loginAccountRefillSecs)
		}
	})
}

// Handlers defer Fail, so it also runs after another outcome.
func TestLoginAttemptEndsOnce(t *testing.T) {
	limiter := newLoginLimiter()
	ip, account, now := "203.0.113.9", "admin", time.Now()
	for _, end := range []func(*LoginAttempt){(*LoginAttempt).Refund, (*LoginAttempt).Succeed} {
		attempt, _, _ := limiter.tryReserve(ip, account, now)
		end(attempt)
		attempt.Fail()
		attempt.Fail()
		requireFullBuckets(t, limiter)
	}

	attempt, _, _ := limiter.tryReserve(ip, account, now)
	attempt.Fail()
	attempt.Refund()
	attempt.Succeed()
	if bucket := limiter.accounts[account]; bucket.tokens != loginAccountBurst-1 || bucket.held != 0 {
		t.Fatalf("after a failed attempt the account has %+v", bucket)
	}
	if bucket := limiter.ips[ip]; bucket.tokens != loginIPBurst-1 || bucket.held != 0 {
		t.Fatalf("after a failed attempt the address has %+v", bucket)
	}
}
