package attempts

import (
	"errors"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const (
	rightSecret = "the right one"
	oldSecret   = "the one before"
	visitor     = "203.0.113.9"
)

// secretTest sends secrets to a SharedSecret. Comparing one takes a moment, so a limit that
// counts afterwards has let everything in by then that arrived together.
type secretTest struct {
	*testing.T
	limit   *SharedSecret
	mu      sync.Mutex
	guesses int // how many different ones guess has returned
	seen    int // how many secrets were compared
}

// testSecret runs a test on a fake clock.
func testSecret(t *testing.T, test func(s *secretTest)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { test(&secretTest{T: t, limit: NewSharedSecret()}) })
}

// guess returns a wrong secret that was not sent before.
func (s *secretTest) guess() string {
	s.guesses++
	return "guess " + strconv.Itoa(s.guesses)
}

func (s *secretTest) check(address, secret string) Verdict {
	verdict, err := s.limit.Check(address, secret, func() (bool, error) {
		s.mu.Lock()
		s.seen++
		s.mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		return secret == rightSecret, nil
	})
	if err != nil {
		s.Error(err)
	}
	return verdict
}

func answer(verdict Verdict) string {
	switch {
	case verdict.Right:
		return "right"
	case verdict.RetryAfter > 0:
		return "wait"
	}
	return "wrong"
}

func (s *secretTest) want(want, address, secret string) {
	s.Helper()
	if got := answer(s.check(address, secret)); got != want {
		s.Fatalf("%q from %q: %s, want %s", secret, address, got, want)
	}
}

// wantTries uses up the tries that address has left and fails unless there are n.
func (s *secretTest) wantTries(n int, address string) {
	s.Helper()
	for i := range n + 1 {
		want := "wrong"
		if i == n {
			want = "wait"
		}
		if got := answer(s.check(address, s.guess())); got != want {
			s.Fatalf("guess %d from %q: %s, want %s: there must be %d tries left", i+1, address, got, want, n)
		}
	}
}

// together sends secrets from the visitor at the same moment.
func (s *secretTest) together(secrets []string) []Verdict {
	verdicts := make([]Verdict, len(secrets))
	var wg sync.WaitGroup
	for i, secret := range secrets {
		wg.Go(func() { verdicts[i] = s.check(visitor, secret) })
	}
	wg.Wait()
	return verdicts
}

func countAnswers(verdicts []Verdict) map[string]int {
	counts := map[string]int{}
	for _, verdict := range verdicts {
		counts[answer(verdict)]++
	}
	return counts
}

func TestSharedSecretBurstComparesNoMoreThanTheLimit(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		var secrets []string
		for range burstSize {
			secrets = append(secrets, s.guess())
		}
		verdicts := s.together(secrets)
		if counts := countAnswers(verdicts); counts["wrong"] != secretBurst || counts["wait"] != burstSize-secretBurst || s.seen != secretBurst {
			s.Fatalf("%d guesses at once were answered with %v and %d were compared, want %d", burstSize, counts, s.seen, secretBurst)
		}
		counted, last := 0, 0
		for i, verdict := range verdicts {
			if verdict.Counted {
				counted++
			}
			if verdict.Last {
				last++
			}
			if verdict.RetryAfter > 0 && (verdict.RetryAfter > secretRefill || verdict.RetryAfter <= secretRefill-time.Second) {
				s.Fatalf("guess %d has to wait %v, want about %v", i+1, verdict.RetryAfter, secretRefill)
			}
		}
		if counted != secretBurst || last != 1 {
			s.Fatalf("%d guesses cost a try and %d were the last, want %d and 1", counted, last, secretBurst)
		}

		// Now nothing is looked at. The right one gets the same answer as any other, or a
		// guess would find it out.
		s.want("wait", visitor, rightSecret)
		s.want("wait", visitor, secrets[0])
		if s.seen != secretBurst {
			s.Fatal("a secret was compared after the tries were used up")
		}
		s.want("right", "203.0.113.10", rightSecret)
	})
}

// There are more right ones than tries, and some wrong ones among them. None of the right ones
// may be turned away, or cost a try.
func TestSharedSecretRightOnesTogetherAllPass(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		const wrongOnes = secretBurst - 1
		var secrets []string
		for range wrongOnes {
			secrets = append(secrets, s.guess())
		}
		for range burstSize {
			secrets = append(secrets, rightSecret)
		}
		if counts := countAnswers(s.together(secrets)); counts["right"] != burstSize || counts["wrong"] != wrongOnes {
			s.Fatalf("%d right and %d wrong ones were answered with %v", burstSize, wrongOnes, counts)
		}
		s.wantTries(1, visitor)
	})
}

// An agent with an old key comes back every few seconds until somebody repairs it, and a
// browser may send an old cookie even more often. Others at their address have the right one.
func TestSharedSecretRepeatingAWrongOneIsNoGuess(t *testing.T) {
	for name, pause := range map[string]time.Duration{"agent": 5 * time.Second, "browser": time.Second / 2} {
		t.Run(name, func(t *testing.T) {
			testSecret(t, func(s *secretTest) {
				const hours = 6
				counted := 0
				for start := time.Now(); time.Since(start) < hours*time.Hour; time.Sleep(pause) {
					verdict := s.check(visitor, oldSecret)
					if verdict.Right {
						s.Fatal("a wrong secret passed")
					}
					if verdict.Counted {
						counted++
					}
					s.want("right", visitor, rightSecret)
				}
				if most := int(hours * time.Hour / repeatFree); counted == 0 || counted > most {
					s.Fatalf("it cost %d tries in %d hours, want one every %v", counted, hours, repeatFree)
				}
				time.Sleep(secretRefill)
				s.wantTries(secretBurst, visitor)
			})
		})
	}
}

// Repeating a wrong one tells nobody anything, but a flood of it ends like one of guesses.
func TestSharedSecretLimitsRepetitions(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		secrets := make([]string, burstSize)
		for i := range secrets {
			secrets[i] = oldSecret
		}
		verdicts := s.together(secrets)
		if counts := countAnswers(verdicts); counts["wrong"] != secretBurst || counts["wait"] != burstSize-secretBurst {
			s.Fatalf("the same wrong secret %d times was answered with %v, want %d refusals", burstSize, counts, secretBurst)
		}
		counted := 0
		for _, verdict := range verdicts {
			if verdict.Counted {
				counted++
			}
			if verdict.RetryAfter > repeatRefill {
				s.Fatalf("it has to wait %v, want at most %v", verdict.RetryAfter, repeatRefill)
			}
		}
		if counted != 1 {
			s.Fatalf("it cost %d tries, want 1", counted)
		}
		time.Sleep(repeatRefill)
		s.want("wrong", visitor, oldSecret)
		s.want("wait", visitor, oldSecret)
		s.want("right", visitor, rightSecret)
		s.wantTries(secretBurst-1, visitor)
	})
}

func TestSharedSecretTriesComeBackOneByOne(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		s.wantTries(secretBurst, visitor)
		wait := s.check(visitor, rightSecret).RetryAfter
		if wait <= 0 || wait > secretRefill {
			s.Fatalf("a right one has to wait %v, want at most %v", wait, secretRefill)
		}
		time.Sleep(wait - time.Millisecond)
		if left := s.check(visitor, rightSecret).RetryAfter; left != time.Millisecond {
			s.Fatalf("a millisecond early it has to wait %v", left)
		}
		time.Sleep(time.Millisecond)
		s.want("right", visitor, rightSecret)
		s.wantTries(1, visitor)

		time.Sleep(3 * secretRefill)
		s.wantTries(3, visitor)
		time.Sleep(24 * time.Hour)
		s.wantTries(secretBurst, visitor)
	})
}

// If the right secret is not known, nobody has it, and nobody has guessed.
func TestSharedSecretFaultIsNoTry(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		fault := errors.New("database is locked")
		for i := range 4 * secretBurst {
			verdict, err := s.limit.Check(visitor, s.guess(), func() (bool, error) { return i%2 == 0, fault })
			if !errors.Is(err, fault) || verdict != (Verdict{}) {
				s.Fatalf("check %d: %+v, %v", i+1, verdict, err)
			}
		}
		s.wantTries(secretBurst, visitor)
	})
}

// The try of an attempt that ends without a verdict must not stay taken for good.
func TestSharedSecretPanicEndsTheAttempt(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		func() {
			defer func() { _ = recover() }()
			_, _ = s.limit.Check(visitor, oldSecret, func() (bool, error) { panic("test") })
			s.Error("the panic was lost")
		}()
		if _, held := s.limit.guesses.Stats(); held != 0 {
			s.Fatalf("an attempt that is over still holds %d tries", held)
		}
		s.wantTries(secretBurst-1, visitor)
	})
}

// One computer has every address of an IPv6 network of 64 bits.
func TestSharedSecretCountsByNetwork(t *testing.T) {
	for name, tc := range map[string]struct{ address, same, other string }{
		"IPv4":         {"203.0.113.9", "203.0.113.9", "203.0.113.10"},
		"IPv4 as IPv6": {"203.0.113.9", "::ffff:203.0.113.9", "::ffff:203.0.113.10"},
		"IPv6":         {"2001:db8:0:1::1", "2001:db8:0:1:ffff:ffff:ffff:ffff", "2001:db8:0:2::1"},
		"IPv6 zone":    {"fe80::1%eth0", "fe80::2%eth1", "fe80:0:0:1::1%eth0"},
		"unknown":      {"", "", "203.0.113.9"},
	} {
		t.Run(name, func(t *testing.T) {
			testSecret(t, func(s *secretTest) {
				s.wantTries(secretBurst, tc.address)
				s.want("wait", tc.same, rightSecret)
				s.want("wait", tc.same, oldSecret)
				s.want("right", tc.other, rightSecret)
				s.wantTries(secretBurst, tc.other)
			})
		})
	}
}

// Anybody can send wrong secrets, and must not be able to fill the log with them.
func TestSharedSecretLimitsLogLines(t *testing.T) {
	testSecret(t, func(s *secretTest) {
		count := func() (lines int) {
			for range 1000 {
				if s.limit.MayLog() {
					lines++
				}
			}
			return lines
		}
		if got := count(); got != linesBurst {
			s.Fatalf("%d lines at once, want %d", got, linesBurst)
		}
		time.Sleep(linesRefill)
		if got := count(); got != 1 {
			s.Fatalf("%d lines after %v, want 1", got, linesRefill)
		}
	})
}
