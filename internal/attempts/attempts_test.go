package attempts

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

// Most tests use the limits of the login form: an attempt takes a try of its address and one
// of its account, and a success forgives the account.
var (
	byAddress = Rule{Burst: 10, Refill: 90 * time.Second}
	byAccount = Rule{Burst: 5, Refill: 300 * time.Second, Forgive: true}
)

func newLoginLimiter() *Limiter { return New(byAddress, byAccount) }

const burstSize = 60

// wrong makes one wrong attempt, which the limit must still allow.
func wrong(t *testing.T, limiter *Limiter, now time.Time, keys ...string) (last bool) {
	t.Helper()
	attempt, retryAfter, _ := limiter.Try(now, keys...)
	if attempt == nil {
		t.Fatalf("%v has to wait %v", keys, retryAfter)
	}
	return attempt.Fail()
}

// throttled reports whether the limit has been reached, and for how long.
func throttled(limiter *Limiter, now time.Time, keys ...string) (bool, time.Duration) {
	attempt, retryAfter, ended := limiter.Try(now, keys...)
	if attempt != nil {
		attempt.Refund()
	}
	return attempt == nil && ended == nil, retryAfter
}

// floodIP gives every i an address of its own.
func floodIP(i int) string { return "10.0." + strconv.Itoa(i/256) + "." + strconv.Itoa(i%256) }

// It is a bucket, not a lock: used tries come back, one at a time.
func TestLimiterGivesUsedTriesBackOneByOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := New(byAccount)
		for i := range byAccount.Burst {
			if last := wrong(t, limiter, time.Now(), "admin"); last != (i == byAccount.Burst-1) {
				t.Fatalf("wrong attempt %d reports last = %v", i+1, last)
			}
		}
		for range 2 {
			if refused, retryAfter := throttled(limiter, time.Now(), "admin"); !refused || retryAfter != byAccount.Refill {
				t.Fatalf("over the limit: refused = %v, retry-after = %v", refused, retryAfter)
			}
			time.Sleep(byAccount.Refill - time.Second)
			if refused, retryAfter := throttled(limiter, time.Now(), "admin"); !refused || retryAfter != time.Second {
				t.Fatalf("a second early: refused = %v, retry-after = %v", refused, retryAfter)
			}
			time.Sleep(time.Second)
			if last := wrong(t, limiter, time.Now(), "admin"); !last {
				t.Fatal("more than one try came back")
			}
		}
	})
}

// Leaving out a key would leave out its limit.
func TestLimiterNeedsAKeyForEachRule(t *testing.T) {
	for _, keys := range [][]string{{}, {"203.0.113.9"}, {"203.0.113.9", "admin", "more"}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%d keys for two rules were accepted", len(keys))
				}
			}()
			newLoginLimiter().Reserve(keys...)
		}()
	}
}

// A bucket that nobody asks for is forgotten after a while. If tries were still missing then,
// they would all be back at once.
func TestLimiterNeedsRulesThatRefillInTime(t *testing.T) {
	New(Rule{Burst: 5, Refill: EntryTTL / 5})
	defer func() {
		if recover() == nil {
			t.Error("a bucket may be forgotten before it is full again")
		}
	}()
	New(Rule{Burst: 5, Refill: EntryTTL/5 + time.Second})
}

// TestLimiterStaysBounded: a flood of distinct keys must not grow memory without limit.
//
// Each attempt has an address and an account of its own. Otherwise the limit would
// refuse most of them, and a refused attempt adds nothing.
func TestLimiterStaysBounded(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()

	for i := range MaxEntries + 100 {
		wrong(t, limiter, now, floodIP(i), "flood"+strconv.Itoa(i))
	}

	for i, buckets := range limiter.buckets {
		if len(buckets) != MaxEntries {
			t.Fatalf("map %d holds %d entries, want %d", i, len(buckets), MaxEntries)
		}
	}
}

// TestLimiterDeniedAttemptsDoNotCreateBuckets: an attempt that is denied, or has to wait
// for others first, must not add entries to the maps.
//
// It used to. Both keys were looked up through the creating accessor, so a
// request already denied by the IP bucket still inserted an account bucket — and
// the account map is bounded, which is what made the lockout below reachable.
func TestLimiterDeniedAttemptsDoNotCreateBuckets(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	ip := "203.0.113.9"
	for i := range byAddress.Burst - 1 {
		wrong(t, limiter, now, ip, "user"+strconv.Itoa(i))
	}
	last, _, _ := limiter.Try(now, ip, "last")

	for i := range 1000 {
		if attempt, _, ended := limiter.Try(now, ip, "waits"+strconv.Itoa(i)); attempt != nil || ended == nil {
			t.Fatal("an attempt did not wait for the one that holds the last token")
		}
	}
	last.Fail()
	for i := range 1000 {
		if attempt, _, ended := limiter.Try(now, ip, "denied"+strconv.Itoa(i)); attempt != nil || ended != nil {
			t.Fatal("an attempt from a drained address was not refused")
		}
		limiter.Allow(now, ip, "asks"+strconv.Itoa(i))
		limiter.Take(now, ip, "takes"+strconv.Itoa(i))
		limiter.Forgive("192.0.2.1", "forgiven"+strconv.Itoa(i))
	}

	if ips, accounts := len(limiter.buckets[0]), len(limiter.buckets[1]); ips != 1 || accounts != byAddress.Burst {
		t.Fatalf("%d account and %d IP buckets after %d attempts from one address", accounts, ips, byAddress.Burst)
	}
}

// TestLimiterFullMapDoesNotLockOutNewAccount is the regression test for the lockout:
// ~4096 cheap requests carrying distinct usernames must not be able to lock the only
// admin out.
//
// The old full-map branch returned a zero-token bucket that was never stored, so
// it never refilled: every account absent from the map got 429 with a full
// Retry-After for as long as the attacker kept the map topped up. Recovery was a
// process restart. A bucket that does not exist means "no failures recorded", so
// an unknown account must be allowed.
func TestLimiterFullMapDoesNotLockOutNewAccount(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()

	for i := range MaxEntries {
		wrong(t, limiter, now, floodIP(i), "flood"+strconv.Itoa(i))
	}
	if accounts := len(limiter.buckets[1]); accounts < MaxEntries {
		t.Fatalf("expected the account map to be full, got %d entries", accounts)
	}

	for i := range byAccount.Burst {
		if refused, retry := throttled(limiter, now, "203.0.113.9", "admin"); refused {
			t.Fatalf("the admin was locked out by a full account map after %d attempts (retry-after %v)", i, retry)
		}
		wrong(t, limiter, now, "203.0.113.9", "admin")
	}
	if refused, _ := throttled(limiter, now, "203.0.113.9", "admin"); !refused {
		t.Fatal("a full account map lifted the limit")
	}
}

// TestLimiterFullMapEvictsOldest: a full map makes room by dropping the entry seen
// longest ago, so a flood costs the attacker its own oldest entries rather than locking
// everyone else out.
func TestLimiterFullMapEvictsOldest(t *testing.T) {
	// The clock of a bubble gives every entry an age of its own. The real one moves in steps
	// on Windows, and of entries that are equally old any may go.
	synctest.Test(t, func(t *testing.T) {
		limiter := newLoginLimiter()
		// One more than the map holds, and all within the TTL: what goes is evicted.
		for i := range MaxEntries + 1 {
			wrong(t, limiter, time.Now(), floodIP(i), "flood"+strconv.Itoa(i))
			time.Sleep(time.Millisecond)
		}
		if _, ok := limiter.buckets[1]["flood0"]; ok {
			t.Error("the oldest account bucket should have been evicted to make room")
		}
		for _, i := range []int{1, MaxEntries} {
			if _, ok := limiter.buckets[1]["flood"+strconv.Itoa(i)]; !ok {
				t.Errorf("account bucket %d should still be present", i)
			}
		}
	})
}

// TestLimiterExpiresIdleEntries: entries are cleaned up after the TTL, so a long-running
// panel does not accumulate them.
func TestLimiterExpiresIdleEntries(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	wrong(t, limiter, now, "203.0.113.9", "admin")

	later := now.Add(EntryTTL + CleanupInterval)
	wrong(t, limiter, later, "192.0.2.1", "other")

	if ips, accounts := len(limiter.buckets[0]), len(limiter.buckets[1]); ips != 1 || accounts != 1 {
		t.Fatalf("%d addresses and %d accounts are kept, want only the latest", ips, accounts)
	}
}

// The tests below are about attempts that overlap. In a synctest bubble the clock only
// moves while everyone waits, so they can tell an answer that came at once from one that
// came after a wait.

type reservation struct {
	attempt    *Attempt
	retryAfter time.Duration
	waited     time.Duration
}

// reserveTogether asks for n attempts at the same moment. When it returns, each of them
// has its answer or waits for one.
func reserveTogether(t *testing.T, limiter *Limiter, n int, keys func(i int) []string) <-chan reservation {
	// A bubble must not end while somebody waits in it, not even after a failure.
	t.Cleanup(func() { time.Sleep(OutcomeWait) })
	answers := make(chan reservation, n)
	asked := time.Now()
	for i := range n {
		go func() {
			attempt, retryAfter := limiter.Reserve(keys(i)...)
			answers <- reservation{attempt, retryAfter, time.Since(asked)}
		}()
	}
	synctest.Wait()
	return answers
}

// overlaps are the ways in which attempts can share a bucket, with the rule that limits them.
var overlaps = []struct {
	name  string
	keys  func(i int) []string
	limit Rule
}{
	{"one account from one address", func(int) []string { return []string{"203.0.113.9", "admin"} }, byAccount},
	{"one account from many addresses", func(i int) []string { return []string{floodIP(i), "admin"} }, byAccount},
	{"many accounts from one address", func(i int) []string { return []string{"203.0.113.9", "user" + strconv.Itoa(i)} }, byAddress},
}

// However many attempts arrive together, only as many as the limit allows are ever under
// way, and once those have failed nobody takes their place.
func TestLimiterCountsAttemptsUnderWay(t *testing.T) {
	for _, tc := range overlaps {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				answers := reserveTogether(t, newLoginLimiter(), burstSize, tc.keys)
				if len(answers) != tc.limit.Burst {
					t.Fatalf("%d attempts are under way at once, want %d", len(answers), tc.limit.Burst)
				}
				for i := range tc.limit.Burst {
					answer := <-answers
					if answer.attempt == nil {
						t.Fatal("an attempt within the limit was refused")
					}
					time.Sleep(time.Second / 10)
					if last := answer.attempt.Fail(); last != (i == tc.limit.Burst-1) {
						t.Fatalf("failure %d reports last = %v", i+1, last)
					}
				}
				synctest.Wait()
				if len(answers) != burstSize-tc.limit.Burst {
					t.Fatalf("%d attempts have an answer after the last failure, want all %d", len(answers), burstSize-tc.limit.Burst)
				}
				for range burstSize - tc.limit.Burst {
					answer := <-answers
					if answer.attempt != nil {
						t.Fatal("an attempt over the limit was allowed")
					}
					if answer.retryAfter <= tc.limit.Refill-OutcomeWait || answer.retryAfter > tc.limit.Refill {
						t.Fatalf("retry-after = %v, want about %v", answer.retryAfter, tc.limit.Refill)
					}
				}
			})
		})
	}
}

// An attempt that turns out right, or was not judged, makes room for one that waits.
func TestLimiterLetsWaitingAttemptsIn(t *testing.T) {
	for _, outcome := range []struct {
		name string
		end  func(*Attempt)
	}{{"right", (*Attempt).Succeed}, {"not judged", (*Attempt).Refund}} {
		for _, tc := range overlaps {
			t.Run(outcome.name+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					limiter := newLoginLimiter()
					answers := reserveTogether(t, limiter, burstSize, tc.keys)
					for left := burstSize; left > 0; left-- {
						if len(answers) != min(left, tc.limit.Burst) {
							t.Fatalf("%d of the last %d attempts are under way, want %d", len(answers), left, min(left, tc.limit.Burst))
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

func requireFullBuckets(t *testing.T, limiter *Limiter) {
	t.Helper()
	for i, buckets := range limiter.buckets {
		for key, b := range buckets {
			if b.tokens != float64(limiter.rules[i].Burst) || b.held != 0 || b.ended != nil {
				t.Fatalf("%s has %+v", key, b)
			}
		}
	}
}

// The wait has an end, costs nothing, and does not concern anyone else.
func TestLimiterStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := newLoginLimiter()
		answers := reserveTogether(t, limiter, byAccount.Burst+1, overlaps[0].keys)
		var underWay []*Attempt
		for range byAccount.Burst {
			underWay = append(underWay, (<-answers).attempt)
		}
		if _, held := limiter.Stats(); held != 2*byAccount.Burst {
			t.Fatalf("%d attempts under way hold %d tokens", byAccount.Burst, held)
		}

		if attempt, _ := limiter.Reserve("192.0.2.1", "other"); attempt == nil {
			t.Fatal("another account had to wait")
		} else {
			attempt.Refund()
		}
		if last := <-answers; last.attempt != nil || last.waited != OutcomeWait || last.retryAfter != OutcomeWait {
			t.Fatalf("the attempt over the limit got %+v, want a refusal after %v", last, OutcomeWait)
		}

		for _, attempt := range underWay {
			attempt.Refund()
		}
		requireFullBuckets(t, limiter)
		if buckets, held := limiter.Stats(); buckets != 4 || held != 0 {
			t.Fatalf("two addresses and two accounts are reported as %d buckets with %d tokens held", buckets, held)
		}
	})
}

// A success forgives earlier failures, but not an attempt that is still under way: that one
// may be somebody else's guess. It forgives only where the rule says so.
func TestLimiterSuccessKeepsAttemptsUnderWay(t *testing.T) {
	now := time.Now()
	for name, succeed := range map[string]func(*Limiter, *Attempt){
		"by an attempt": func(_ *Limiter, attempt *Attempt) { attempt.Succeed() },
		"without one": func(limiter *Limiter, attempt *Attempt) {
			attempt.Refund()
			limiter.Forgive("admin")
		},
	} {
		for _, forgive := range []bool{true, false} {
			t.Run(name+"/"+strconv.FormatBool(forgive), func(t *testing.T) {
				rule := Rule{Burst: 5, Refill: 300 * time.Second, Forgive: forgive}
				limiter := New(rule)
				wrong(t, limiter, now, "admin")
				var underWay []*Attempt
				for range rule.Burst - 1 {
					attempt, _, _ := limiter.Try(now, "admin")
					underWay = append(underWay, attempt)
				}
				succeed(limiter, underWay[0])
				for _, attempt := range underWay[1:] {
					attempt.Fail()
				}
				left := rule.Burst - len(underWay[1:])
				if !forgive {
					left-- // the first failure still counts
				}
				for range left {
					wrong(t, limiter, now, "admin")
				}
				if refused, _ := throttled(limiter, now, "admin"); !refused {
					t.Fatal("a success forgave more than the failures before it")
				}
			})
		}
	}
}

// A full bucket cannot save up the time that an attempt takes.
func TestLimiterDoesNotRefillAFullBucket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := New(byAccount)
		for _, end := range []func(*Attempt){(*Attempt).Succeed, func(a *Attempt) { a.Fail() }} {
			attempt, _ := limiter.Reserve("admin")
			time.Sleep(3 * time.Second)
			end(attempt)
		}
		for range byAccount.Burst - 1 {
			wrong(t, limiter, time.Now(), "admin")
		}
		if _, retryAfter := throttled(limiter, time.Now(), "admin"); retryAfter != byAccount.Refill {
			t.Fatalf("retry-after = %v, want the full %v", retryAfter, byAccount.Refill)
		}
	})
}

// Handlers defer Fail, so it also runs after another outcome.
func TestAttemptEndsOnce(t *testing.T) {
	limiter := New(byAccount)
	now := time.Now()
	for _, end := range []func(*Attempt){(*Attempt).Refund, (*Attempt).Succeed} {
		attempt, _, _ := limiter.Try(now, "admin")
		end(attempt)
		attempt.Fail()
		attempt.Fail()
		requireFullBuckets(t, limiter)
	}

	attempt, _, _ := limiter.Try(now, "admin")
	attempt.Fail()
	attempt.Refund()
	attempt.Succeed()
	if b := limiter.buckets[0]["admin"]; b.tokens != float64(byAccount.Burst-1) || b.held != 0 {
		t.Fatalf("after a failed attempt the account has %+v", b)
	}
}

// Take leaves nobody anything to wait for: it uses a try up or refuses at once.
func TestTakeUsesATryUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		limiter := New(byAddress)
		for i := range byAddress.Burst {
			if ok, _ := limiter.Take(time.Now(), "203.0.113.9"); !ok {
				t.Fatalf("take %d was refused", i+1)
			}
		}
		if ok, retryAfter := limiter.Take(time.Now(), "203.0.113.9"); ok || retryAfter != byAddress.Refill {
			t.Fatalf("over the limit: ok = %v, retry-after = %v", ok, retryAfter)
		}
		if ok, _ := limiter.Take(time.Now(), "198.51.100.4"); !ok {
			t.Fatal("another address was refused as well")
		}
		time.Sleep(byAddress.Refill)
		if ok, _ := limiter.Take(time.Now(), "203.0.113.9"); !ok {
			t.Fatal("no try came back")
		}
	})
}

func TestSecondsRoundUp(t *testing.T) {
	for delay, want := range map[time.Duration]int{
		0: 1, time.Millisecond: 1, time.Second: 1, time.Second + 1: 2, 90 * time.Second: 90,
	} {
		if got := Seconds(delay); got != want {
			t.Errorf("Seconds(%v) = %d, want %d", delay, got, want)
		}
	}
}
