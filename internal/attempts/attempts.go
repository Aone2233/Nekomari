// Package attempts limits how many tries at a password or a code are checked.
//
// Every key, such as an address or an account, has a bucket of tries. An attempt takes one
// before anything is checked (Reserve). Checking first and counting afterwards let requests
// that arrived together all pass on the same try. How the attempt ends decides what becomes
// of it: a wrong password or code loses its try, and an attempt that was not judged or was
// right gets it back.
//
// It is a bucket, not a lock. Used tries come back one at a time, so nobody is ever locked
// out for good by someone else's guesses. That property depends on two details that were
// both wrong at first: a denied request must not create buckets (or a flood fills the map),
// and a full map must evict rather than hand out a bucket that is never stored and so never
// refills. See Try and storeLocked.
package attempts

import (
	"math"
	"sync"
	"time"
)

const (
	// OutcomeWait is how long an attempt waits for the outcome of those before it.
	// A password check waits the same time for its turn.
	OutcomeWait = 5 * time.Second

	CleanupInterval = 10 * time.Minute
	// EntryTTL is how long a bucket is kept that nobody asks for. By then it has to be full
	// again, or forgetting it would give tries back early. New sees to that.
	EntryTTL = 30 * time.Minute
	// MaxEntries bounds the buckets of each Rule.
	MaxEntries = 4096
)

// Rule is the limit of one kind of key, such as addresses or accounts.
type Rule struct {
	// Burst is how many tries a key has.
	Burst int
	// Refill is how long it takes until a used one is back.
	Refill time.Duration
	// Forgive gives a key all its tries back when an attempt succeeds.
	Forgive bool
}

type bucket struct {
	rule   Rule
	tokens float64
	// held is how many of the tokens belong to attempts that have not ended yet.
	held int
	// ended is closed when one of those attempts ends. It is nil while nobody waits.
	ended      chan struct{}
	lastRefill time.Time
	lastSeen   time.Time
}

// refill tops the bucket up for the elapsed time, capped at the burst.
func (b *bucket) refill(now time.Time) {
	if elapsed := now.Sub(b.lastRefill); elapsed > 0 {
		b.tokens = min(float64(b.rule.Burst), b.tokens+float64(elapsed)/float64(b.rule.Refill))
		b.lastRefill = now
	}
	b.lastSeen = now
}

// retryAfter is how long until the bucket holds one token again. Attempts under way
// do not count: they may give theirs back.
func (b *bucket) retryAfter() time.Duration {
	if b.tokens >= 1 {
		return 0
	}
	return time.Duration(math.Ceil((1 - b.tokens) * float64(b.rule.Refill)))
}

// free reports whether the bucket has a token that no attempt holds.
func (b *bucket) free() bool { return b.tokens-float64(b.held) >= 1 }

func (b *bucket) take() { b.tokens = max(0, b.tokens-1) }

// wait returns a channel that is closed when a token may have become free.
func (b *bucket) wait() <-chan struct{} {
	if b.ended == nil {
		b.ended = make(chan struct{})
	}
	return b.ended
}

func (b *bucket) wake() {
	if b.ended != nil {
		close(b.ended)
		b.ended = nil
	}
}

// Limiter counts every attempt against one key of each Rule. Its methods take those keys in
// the order in which New was given the rules.
type Limiter struct {
	mu          sync.Mutex
	rules       []Rule
	buckets     []map[string]*bucket // one map for each rule
	lastCleanup time.Time
}

func New(rules ...Rule) *Limiter {
	l := &Limiter{rules: rules}
	for _, rule := range rules {
		if time.Duration(rule.Burst)*rule.Refill > EntryTTL {
			panic("attempts: a bucket would be forgotten before all its tries are back")
		}
		l.buckets = append(l.buckets, map[string]*bucket{})
	}
	return l
}

// Attempt is one try at a password or a code. It holds a token of each of its keys until
// Fail, Refund or Succeed ends it. Only the first of them counts, so a handler defers Fail,
// as it would a transaction's Rollback: whatever leaves the handler without another outcome
// was a failed try.
type Attempt struct {
	limiter *Limiter
	buckets []*bucket
	ended   bool
}

// Fail ends an attempt that was wrong. It loses its tokens. last reports whether that was
// the last try of one of its keys.
func (a *Attempt) Fail() (last bool) {
	a.end(func(b *bucket) {
		b.take()
		last = last || b.tokens < 1
	})
	return last
}

// Refund ends an attempt that was not judged, or that was right without being a reason to
// forgive others. It gets its tokens back.
func (a *Attempt) Refund() {
	a.end(func(*bucket) {})
}

// Succeed ends an attempt that was right. It gets its tokens back, and the failures of its
// keys are forgotten where the Rule says so.
func (a *Attempt) Succeed() {
	a.end((*bucket).forgive)
}

func (a *Attempt) end(outcome func(*bucket)) {
	a.limiter.mu.Lock()
	defer a.limiter.mu.Unlock()
	if a.ended {
		return
	}
	a.ended = true
	now := time.Now()
	for _, b := range a.buckets {
		// The time in which a bucket was full must not refill it later.
		b.refill(now)
		b.held--
		outcome(b)
		b.wake()
	}
}

func (b *bucket) forgive() {
	if b.rule.Forgive {
		b.tokens = float64(b.rule.Burst)
	}
}

// Reserve starts an attempt. It comes before the password or the code is checked, and
// without an attempt nothing may be checked: the caller is told how long to wait.
//
// If the last tokens are held by attempts under way, it is still open whether the limit
// has been reached, and Reserve waits for them to end. Refusing at once would turn right
// ones away only because they arrived together.
func (l *Limiter) Reserve(keys ...string) (*Attempt, time.Duration) {
	giveUp := time.After(OutcomeWait)
	for {
		attempt, retryAfter, ended := l.Try(time.Now(), keys...)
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

// Try is Reserve without the waiting: if only attempts under way are in the way, it returns
// a channel that is closed when one of them has ended.
//
// A request that is denied does not add an entry to the maps. That used to be false:
// both keys of a login were looked up through the creating accessor, so every denied request
// still inserted an account bucket — and the account map is bounded, so ~4096 requests
// carrying distinct usernames filled it. The full-map branch then handed out a
// zero-token bucket that was never stored, which therefore never refilled: every account
// not already in the map, the admin's included, got 429 with a full Retry-After for as
// long as the attacker kept the map topped up. That is the hard-lockout-as-DoS this
// limiter exists to avoid.
func (l *Limiter) Try(now time.Time, keys ...string) (attempt *Attempt, retryAfter time.Duration, ended <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	buckets := l.peekLocked(now, keys)
	if retryAfter := spent(buckets); retryAfter > 0 {
		return nil, retryAfter, nil
	}
	for _, b := range buckets {
		if !b.free() {
			return nil, OutcomeWait, b.wait()
		}
	}
	l.storeLocked(keys, buckets)
	for _, b := range buckets {
		b.held++
	}
	return &Attempt{limiter: l, buckets: buckets}, 0, nil
}

// Take uses a try up if there is one left. It is for requests that count whatever becomes of
// them, so there is no outcome to wait for.
func (l *Limiter) Take(now time.Time, keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	buckets := l.peekLocked(now, keys)
	if retryAfter := spent(buckets); retryAfter > 0 {
		return false, retryAfter
	}
	l.storeLocked(keys, buckets)
	for _, b := range buckets {
		b.take()
	}
	return true, 0
}

// Allow reports whether there is a try left. It counts nothing, so it is only for a request
// that leaves nothing to guess. Whatever checks a password or a code needs an attempt from
// Reserve.
func (l *Limiter) Allow(now time.Time, keys ...string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	retryAfter := spent(l.peekLocked(now, keys))
	return retryAfter == 0, retryAfter
}

// Forgive does without an attempt what one does that succeeds. Attempts that are still under
// way keep their tokens.
func (l *Limiter) Forgive(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, b := range l.peekLocked(time.Now(), keys) {
		b.forgive()
		b.wake()
	}
}

// Stats counts the buckets, and the tokens that attempts under way hold. An attempt that a
// handler forgets to end would keep its tokens forever, which is what tests look for.
func (l *Limiter) Stats() (buckets, held int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, kept := range l.buckets {
		buckets += len(kept)
		for _, b := range kept {
			held += b.held
		}
	}
	return buckets, held
}

// Seconds turns a delay into whole seconds for a Retry-After header. It rounds up, and is never
// below one.
func Seconds(delay time.Duration) int {
	return max(1, int(math.Ceil(delay.Seconds())))
}

// spent is how long until every bucket holds a token again, or 0 if they do.
func spent(buckets []*bucket) (retryAfter time.Duration) {
	for _, b := range buckets {
		retryAfter = max(retryAfter, b.retryAfter())
	}
	return retryAfter
}

// peekLocked returns the bucket of each key without keeping new ones. An unknown key means
// "no failures recorded", so it reports a full bucket — which is what makes it safe to
// ask for a request that is about to be denied.
func (l *Limiter) peekLocked(now time.Time, keys []string) []*bucket {
	if len(keys) != len(l.rules) {
		// Going on would leave out a limit.
		panic("attempts: there must be one key for each rule")
	}
	l.cleanupLocked(now)
	buckets := make([]*bucket, len(keys))
	for i, key := range keys {
		if b, ok := l.buckets[i][key]; ok {
			b.refill(now)
			buckets[i] = b
			continue
		}
		rule := l.rules[i]
		buckets[i] = &bucket{rule: rule, tokens: float64(rule.Burst), lastRefill: now, lastSeen: now}
	}
	return buckets
}

// storeLocked keeps the buckets that peekLocked has made for new keys.
//
// When a map is full it evicts the least recently seen entry rather than refusing.
// Failing closed here is what turned a bounded map into a lockout: the throwaway
// bucket held zero tokens, was never stored, and so could never refill. Eviction
// means a flood of distinct keys costs the attacker its own entries, and a real
// account always gets a bucket of its own.
func (l *Limiter) storeLocked(keys []string, buckets []*bucket) {
	for i, key := range keys {
		kept := l.buckets[i]
		if _, ok := kept[key]; !ok && len(kept) >= MaxEntries {
			evictOldest(kept)
		}
		kept[key] = buckets[i]
	}
}

// evictOldest drops the entry seen longest ago to make room for a new key.
func evictOldest(buckets map[string]*bucket) {
	var oldestKey string
	var oldest *bucket
	for key, b := range buckets {
		if oldest == nil || b.lastSeen.Before(oldest.lastSeen) {
			oldestKey, oldest = key, b
		}
	}
	delete(buckets, oldestKey)
}

func (l *Limiter) cleanupLocked(now time.Time) {
	if !l.lastCleanup.IsZero() && now.Sub(l.lastCleanup) < CleanupInterval {
		return
	}
	for _, buckets := range l.buckets {
		for key, b := range buckets {
			if now.Sub(b.lastSeen) >= EntryTTL {
				delete(buckets, key)
			}
		}
	}
	l.lastCleanup = now
}
