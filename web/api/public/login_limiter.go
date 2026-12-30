package public

import (
	"math"
	"strings"
	"sync"
	"time"
)

// Login throttling.
//
// Two token buckets bound how many passwords and 2FA codes can be tried:
//
//   - per source IP: burst 10, one token per 90s. Stops a single source from
//     grinding passwords.
//   - per account: burst 5, one token per 5 min. Slows a distributed attack on
//     one account. It is a bucket, not a lock — it refills — so the admin can
//     never be permanently locked out by someone else's guesses. That property
//     depends on two details that were both wrong at first: a denied request must
//     not create buckets (or a flood fills the map), and a full map must evict
//     rather than hand out a bucket that is never stored and so never refills. See
//     tryReserve and bucketLocked.
//
// An attempt takes a token of both before anything is checked (Reserve). Checking
// first and counting afterwards let requests that arrived together all pass on the
// same token. How the attempt ends decides what becomes of its tokens: a wrong
// password or code loses them, and an attempt that was not judged or was right gets
// them back. A fully successful login also clears the account bucket; the IP bucket
// is deliberately left alone, so a valid login cannot launder throttling that other
// attempts earned.
//
// Keys are the source IP and the lowercased username, so an unknown username is
// throttled exactly like a real one and the response cannot be used to probe
// which accounts exist.
const (
	loginIPBurst         = 10.0
	loginIPRefillSeconds = 90.0

	loginAccountBurst      = 5.0
	loginAccountRefillSecs = 300.0

	// loginOutcomeWait is how long an attempt waits for the outcome of those before it.
	// A password check waits the same time for its turn.
	loginOutcomeWait = 5 * time.Second

	loginLimiterCleanupInterval = 10 * time.Minute
	loginLimiterEntryTTL        = 30 * time.Minute
	loginLimiterMaxEntries      = 4096
)

type loginBucket struct {
	tokens float64
	// held is how many of the tokens belong to attempts that have not ended yet.
	held int
	// ended is closed when one of those attempts ends. It is nil while nobody waits.
	ended      chan struct{}
	lastRefill time.Time
	lastSeen   time.Time
}

// refill tops the bucket up for the elapsed time, capped at burst.
func (b *loginBucket) refill(now time.Time, burst, refillSeconds float64) {
	if elapsed := now.Sub(b.lastRefill).Seconds(); elapsed > 0 {
		b.tokens = math.Min(burst, b.tokens+elapsed/refillSeconds)
		b.lastRefill = now
	}
	b.lastSeen = now
}

// retryAfter is how long until the bucket holds one token again. Attempts under way
// do not count: they may give theirs back.
func (b *loginBucket) retryAfter(refillSeconds float64) time.Duration {
	if b.tokens >= 1 {
		return 0
	}
	return time.Duration(math.Ceil((1 - b.tokens) * refillSeconds * float64(time.Second)))
}

// free reports whether the bucket has a token that no attempt holds.
func (b *loginBucket) free() bool { return b.tokens-float64(b.held) >= 1 }

func (b *loginBucket) take() { b.tokens = math.Max(0, b.tokens-1) }

// wait returns a channel that is closed when a token may have become free.
func (b *loginBucket) wait() <-chan struct{} {
	if b.ended == nil {
		b.ended = make(chan struct{})
	}
	return b.ended
}

func (b *loginBucket) wake() {
	if b.ended != nil {
		close(b.ended)
		b.ended = nil
	}
}

// loginAccountKey is the name an account has in the limiter, whichever way it signs in.
func loginAccountKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

type loginLimiter struct {
	mu          sync.Mutex
	ips         map[string]*loginBucket
	accounts    map[string]*loginBucket
	lastCleanup time.Time
}

var defaultLoginLimiter = newLoginLimiter()

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{ips: map[string]*loginBucket{}, accounts: map[string]*loginBucket{}}
}

// LoginAttempt is one try at a password or a code. It holds a token of its IP and one
// of its account until Fail, Refund or Succeed ends it. Only the first of them counts,
// so a handler defers Fail, as it would a transaction's Rollback: whatever leaves the
// handler without another outcome was a failed try.
type LoginAttempt struct {
	limiter     *loginLimiter
	ip, account *loginBucket
	ended       bool
}

// Fail ends an attempt that was wrong. It loses its tokens.
func (a *LoginAttempt) Fail() {
	a.end(func() {
		a.ip.take()
		a.account.take()
	})
}

// Refund ends an attempt that was not judged, or that was right without finishing a
// sign-in. It gets its tokens back.
func (a *LoginAttempt) Refund() {
	a.end(func() {})
}

// Succeed ends an attempt that was right. It gets its tokens back, and the failures of
// the account are forgotten.
func (a *LoginAttempt) Succeed() {
	a.end(func() { a.account.tokens = loginAccountBurst })
}

func (a *LoginAttempt) end(outcome func()) {
	a.limiter.mu.Lock()
	defer a.limiter.mu.Unlock()
	if a.ended {
		return
	}
	a.ended = true
	// The time in which a bucket was full must not refill it later.
	now := time.Now()
	a.ip.refill(now, loginIPBurst, loginIPRefillSeconds)
	a.account.refill(now, loginAccountBurst, loginAccountRefillSecs)
	a.ip.held--
	a.account.held--
	outcome()
	a.ip.wake()
	a.account.wake()
}

// Reserve starts an attempt. It comes before the password or the code is checked, and
// without an attempt nothing may be checked: the caller is told how long to wait.
//
// If the last tokens are held by attempts under way, it is still open whether the limit
// has been reached, and Reserve waits for them to end. Refusing at once would turn right
// logins away only because they arrived together.
func (l *loginLimiter) Reserve(ip, account string) (*LoginAttempt, time.Duration) {
	giveUp := time.After(loginOutcomeWait)
	for {
		attempt, retryAfter, ended := l.tryReserve(ip, account, time.Now())
		if ended == nil {
			return attempt, retryAfter
		}
		select {
		case <-ended:
		case <-giveUp:
			return nil, retryAfter
		}
	}
}

// tryReserve is Reserve without the waiting: if only attempts under way are in the way,
// it returns a channel that is closed when one of them has ended.
//
// A request that is denied does not add an entry to the maps. That used to be false:
// both keys were looked up through the creating accessor, so every denied request still
// inserted an account bucket — and the account map is bounded, so ~4096 requests
// carrying distinct usernames filled it. The full-map branch then handed out a
// zero-token bucket that was never stored, which therefore never refilled: every account
// not already in the map, the admin's included, got 429 with a full Retry-After for as
// long as the attacker kept the map topped up. That is the hard-lockout-as-DoS this
// limiter exists to avoid.
func (l *loginLimiter) tryReserve(ip, account string, now time.Time) (*LoginAttempt, time.Duration, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ipBucket, accountBucket := l.peekBothLocked(ip, account, now)
	if retryAfter := spent(ipBucket, accountBucket); retryAfter > 0 {
		return nil, retryAfter, nil
	}
	for _, bucket := range []*loginBucket{ipBucket, accountBucket} {
		if !bucket.free() {
			return nil, loginOutcomeWait, bucket.wait()
		}
	}
	attempt := &LoginAttempt{
		limiter: l,
		ip:      l.bucketLocked(l.ips, ip, now, loginIPBurst, loginIPRefillSeconds),
		account: l.bucketLocked(l.accounts, account, now, loginAccountBurst, loginAccountRefillSecs),
	}
	attempt.ip.held++
	attempt.account.held++
	return attempt, 0, nil
}

// Allow reports whether the limit has been reached. It counts nothing, so it is only for
// a sign-in that leaves nothing to guess. Whatever checks a password or a code needs an
// attempt from Reserve.
func (l *loginLimiter) Allow(ip, account string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	retryAfter := spent(l.peekBothLocked(ip, account, now))
	return retryAfter == 0, retryAfter
}

// Reset clears an account's failures after a fully successful login. Attempts that are
// still under way keep their tokens.
func (l *loginLimiter) Reset(account string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket := l.peekLocked(l.accounts, account, time.Now(), loginAccountBurst, loginAccountRefillSecs)
	bucket.tokens = loginAccountBurst
	bucket.wake()
}

// spent is how long until both buckets hold a token again, or 0 if they do.
func spent(ip, account *loginBucket) time.Duration {
	return max(ip.retryAfter(loginIPRefillSeconds), account.retryAfter(loginAccountRefillSecs))
}

func (l *loginLimiter) peekBothLocked(ip, account string, now time.Time) (ipBucket, accountBucket *loginBucket) {
	l.cleanupLocked(now)
	return l.peekLocked(l.ips, ip, now, loginIPBurst, loginIPRefillSeconds),
		l.peekLocked(l.accounts, account, now, loginAccountBurst, loginAccountRefillSecs)
}

// peekLocked returns an existing bucket without creating one. An unknown key means
// "no failures recorded", so it reports a full bucket — which is what makes it safe to
// ask for a request that is about to be denied.
func (l *loginLimiter) peekLocked(buckets map[string]*loginBucket, key string, now time.Time, burst, refillSeconds float64) *loginBucket {
	if bucket, ok := buckets[key]; ok {
		bucket.refill(now, burst, refillSeconds)
		return bucket
	}
	return &loginBucket{tokens: burst, lastRefill: now, lastSeen: now}
}

// bucketLocked returns the bucket for key, creating a full one when needed.
//
// When a map is full it evicts the least recently seen entry rather than refusing.
// Failing closed here is what turned a bounded map into a lockout: the throwaway
// bucket held zero tokens, was never stored, and so could never refill. Eviction
// means a flood of distinct keys costs the attacker its own entries, and a real
// account always gets a bucket of its own.
func (l *loginLimiter) bucketLocked(buckets map[string]*loginBucket, key string, now time.Time, burst, refillSeconds float64) *loginBucket {
	if bucket, ok := buckets[key]; ok {
		bucket.refill(now, burst, refillSeconds)
		return bucket
	}
	if len(buckets) >= loginLimiterMaxEntries {
		l.evictOldestLocked(buckets)
	}
	bucket := &loginBucket{tokens: burst, lastRefill: now, lastSeen: now}
	buckets[key] = bucket
	return bucket
}

// evictOldestLocked drops the entry seen longest ago to make room for a new key.
func (l *loginLimiter) evictOldestLocked(buckets map[string]*loginBucket) {
	var oldestKey string
	var oldestSeen time.Time
	for key, bucket := range buckets {
		if oldestKey == "" || bucket.lastSeen.Before(oldestSeen) {
			oldestKey, oldestSeen = key, bucket.lastSeen
		}
	}
	if oldestKey != "" {
		delete(buckets, oldestKey)
	}
}

func (l *loginLimiter) consumeLocked(buckets map[string]*loginBucket, key string, now time.Time, burst, refillSeconds float64) {
	l.bucketLocked(buckets, key, now, burst, refillSeconds).take()
}

func (l *loginLimiter) cleanupLocked(now time.Time) {
	if !l.lastCleanup.IsZero() && now.Sub(l.lastCleanup) < loginLimiterCleanupInterval {
		return
	}
	for key, bucket := range l.ips {
		if now.Sub(bucket.lastSeen) >= loginLimiterEntryTTL {
			delete(l.ips, key)
		}
	}
	for key, bucket := range l.accounts {
		if now.Sub(bucket.lastSeen) >= loginLimiterEntryTTL {
			delete(l.accounts, key)
		}
	}
	l.lastCleanup = now
}

// ReserveSensitivePasswordCheck is Reserve for the password of an account that is
// already signed in.
//
// The 2FA re-enrollment endpoint asks the same question as login ("is this the
// account password?") for the same account, so it must spend the same budget: a
// stolen session must not turn re-enrollment into an unlimited password oracle
// that the login limiter cannot see.
func ReserveSensitivePasswordCheck(ip, username string) (*LoginAttempt, time.Duration) {
	return defaultLoginLimiter.Reserve(ip, loginAccountKey(username))
}
