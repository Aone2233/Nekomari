package attempts

import (
	"crypto/sha256"
	"net/netip"
	"time"
)

// The limits of a SharedSecret.
const (
	// secretBurst is how many wrong secrets an address may try. It is also how often in a row
	// it may repeat one of them.
	secretBurst = 10
	// secretRefill is how long it takes until an address may try another one.
	secretRefill = time.Minute
	// repeatRefill is how long it takes until it may repeat the same one again.
	repeatRefill = 10 * time.Second
	// repeatFree is how long a wrong secret can be repeated before it costs another try.
	repeatFree = EntryTTL

	// linesBurst and linesRefill limit what is logged, for all addresses together.
	linesBurst  = 10
	linesRefill = 3 * time.Minute
)

// SharedSecret limits the tries at a secret that belongs to no account, such as the key with
// which nodes register. All that is known about a caller is the address, so every address has
// tries of its own.
//
// The same wrong secret can come again and again without anybody guessing. An agent that was
// installed with an old key sends it after every restart, and a browser sends the cookie of a
// link that has ended with every request. If each of them counted, one such agent or browser
// would use up the tries of everybody at its address. So only the first one costs a try. The
// others have a limit of their own, which is there to stop floods.
type SharedSecret struct {
	guesses *Limiter // by address
	repeats *Limiter // by address and secret
	paid    *Limiter // by address and secret: whether this one has cost its try
	lines   *Limiter // one bucket
}

func NewSharedSecret() *SharedSecret {
	return &SharedSecret{
		guesses: New(Rule{Burst: secretBurst, Refill: secretRefill}),
		repeats: New(Rule{Burst: secretBurst, Refill: repeatRefill}),
		paid:    New(Rule{Burst: 1, Refill: repeatFree}),
		lines:   New(Rule{Burst: linesBurst, Refill: linesRefill}),
	}
}

// Verdict is what became of a secret. It was wrong if it was neither right nor has to wait.
type Verdict struct {
	Right bool
	// RetryAfter is how long the caller has to wait. A right secret has to wait as well once
	// its address has used up its tries: it is not looked at, or a guess would find it out.
	RetryAfter time.Duration
	// Counted is whether the secret cost a try, and Last whether that was the last one.
	Counted, Last bool
}

// Check judges a secret that came from address. right compares it, in constant time, and is
// called while the attempt holds a try of the address. An error of right costs nothing, and
// lets nobody in.
func (s *SharedSecret) Check(address, secret string, right func() (bool, error)) (Verdict, error) {
	address = network(address)
	attempt, retryAfter := s.guesses.Reserve(address)
	if attempt == nil {
		return Verdict{RetryAfter: retryAfter}, nil
	}
	defer attempt.Fail()
	ok, err := right()
	if err != nil || ok {
		attempt.Refund()
		return Verdict{Right: err == nil}, err
	}

	digest := sha256.Sum256([]byte(secret))
	pair := address + " " + string(digest[:])
	if more, retryAfter := s.repeats.Take(time.Now(), pair); !more {
		attempt.Refund()
		return Verdict{RetryAfter: retryAfter}, nil
	}
	if first, _ := s.paid.Take(time.Now(), pair); !first {
		attempt.Refund()
		return Verdict{}, nil
	}
	return Verdict{Counted: true, Last: attempt.Fail()}, nil
}

// MayLog reports whether there is room in the log for another line about a wrong secret.
// Anybody can cause such lines, and from many addresses, so there is a limit to all of them
// together.
func (s *SharedSecret) MayLog() bool {
	room, _ := s.lines.Take(time.Now(), "")
	return room
}

// network is what counts as one address. In IPv6 that is a network of 64 bits, because a
// single computer can use every address in its own.
func network(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}
	prefix, _ := ip.Prefix(64)
	return prefix.String()
}
