package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"
)

// The limit has to hold for codes that arrive together, so these tests send them together.

const (
	sensitiveTestIP        = "203.0.113.40"
	sensitiveTestOperation = "admin:exec"
)

// sensitiveAccount is an account with 2FA whose session asks for sensitive operations.
type sensitiveAccount struct {
	t            *testing.T
	uuid, secret string
}

// newSensitiveAccount also starts a new limiter for the test. An attempt that the gate forgets
// to end would keep its try forever, so there must be none left when the test is over.
func newSensitiveAccount(t *testing.T) *sensitiveAccount {
	t.Helper()
	initWSOriginTestConfig(t)
	previous := sensitive2FALimiter
	sensitive2FALimiter = newSensitive2FALimiter()
	t.Cleanup(func() {
		if _, held := sensitive2FALimiter.Stats(); held != 0 {
			t.Errorf("attempts under way still hold %d tries", held)
		}
		sensitive2FALimiter = previous
	})
	return addSensitiveAccount(t)
}

func addSensitiveAccount(t *testing.T) *sensitiveAccount {
	t.Helper()
	user, err := accounts.CreateAccount("sensitive-"+uuid.NewString(), "test-only-password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = accounts.DeleteAccountByUsername(user.Username)
		dbcore.GetDBInstance().Where("uuid = ?", user.UUID).Delete(&models.Log{})
	})
	factor, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "sensitive"})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.Enable2Fa(user.UUID, factor.Secret()); err != nil {
		t.Fatal(err)
	}
	return &sensitiveAccount{t: t, uuid: user.UUID, secret: factor.Secret()}
}

// try sends a code to the gate and says how it answered: "passed", or why it refused.
func (a *sensitiveAccount) try(code string) string {
	err := VerifySensitive2FACore(a.uuid, code, sensitiveTestIP, sensitiveTestOperation)
	if err == nil {
		return "passed"
	}
	if refusal, ok := Sensitive2FARefusal(err); ok {
		return refusal.Reason
	}
	return "error: " + err.Error()
}

func (a *sensitiveAccount) want(answer, code string) {
	a.t.Helper()
	if got := a.try(code); got != answer {
		a.t.Fatalf("the code %q was answered with %q, want %q", code, got, answer)
	}
}

func (a *sensitiveAccount) codeAt(offset time.Duration) string {
	a.t.Helper()
	code, err := totp.GenerateCode(a.secret, time.Now().Add(offset))
	if err != nil {
		a.t.Fatal(err)
	}
	return code
}

func (a *sensitiveAccount) rightCode() string { return a.codeAt(0) }

// wrongCodes returns n different codes that are not valid around now.
func (a *sensitiveAccount) wrongCodes(n int) []string {
	a.t.Helper()
	valid := map[string]bool{}
	for offset := -2 * time.Minute; offset <= 2*time.Minute; offset += 30 * time.Second {
		valid[a.codeAt(offset)] = true
	}
	var codes []string
	for i := 0; len(codes) < n; i++ {
		if code := fmt.Sprintf("%06d", i); !valid[code] {
			codes = append(codes, code)
		}
	}
	return codes
}

// wantTries uses up the tries that are left and fails unless there are n.
func (a *sensitiveAccount) wantTries(n int) {
	a.t.Helper()
	for i, code := range a.wrongCodes(n + 1) {
		want := "invalid"
		if i == n {
			want = "throttled"
		}
		if got := a.try(code); got != want {
			a.t.Fatalf("wrong code %d was answered with %q, want %q: there must be %d tries left", i+1, got, want, n)
		}
	}
}

// auditLines returns what the audit log says about refused codes, and how often.
func (a *sensitiveAccount) auditLines() map[string]int {
	a.t.Helper()
	var rows []models.Log
	if err := dbcore.GetDBInstance().Where("uuid = ?", a.uuid).Find(&rows).Error; err != nil {
		a.t.Fatal(err)
	}
	lines := map[string]int{}
	for _, row := range rows {
		if row.MsgType != "warn" || row.IP != sensitiveTestIP {
			a.t.Errorf("audit line %q has type %q and address %q", row.Message, row.MsgType, row.IP)
		}
		lines[row.Message]++
	}
	return lines
}

// triedTogether sends all codes at the same moment and counts the answers.
func (a *sensitiveAccount) triedTogether(codes []string) map[string]int {
	answers := make([]string, len(codes))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, code := range codes {
		wg.Go(func() {
			<-start
			answers[i] = a.try(code)
		})
	}
	close(start)
	wg.Wait()
	counts := map[string]int{}
	for _, answer := range answers {
		counts[answer]++
	}
	return counts
}

// holdUserLookups counts the lookups of an account and holds each back for a moment. The gate
// makes one to see whether the account has 2FA, and another to check a code. A limiter that
// counts after the check has let the whole burst in by then.
func holdUserLookups(t *testing.T) *atomic.Int64 {
	t.Helper()
	const name = "test:sensitive-lookups"
	var lookups atomic.Int64
	queries := dbcore.GetDBInstance().Callback().Query()
	if err := queries.After("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			lookups.Add(1)
			time.Sleep(50 * time.Millisecond)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = queries.Remove(name) })
	return &lookups
}

func TestSensitive2FABurstChecksNoMoreThanTheLimit(t *testing.T) {
	a := newSensitiveAccount(t)
	lookups := holdUserLookups(t)
	const burst = 60
	counts := a.triedTogether(a.wrongCodes(burst))
	checked := int(lookups.Load()) - burst
	if counts["invalid"] != sensitive2FABurst || counts["throttled"] != burst-sensitive2FABurst || checked != sensitive2FABurst {
		t.Fatalf("%d parallel wrong codes were answered with %v and %d were checked, want %d", burst, counts, checked, sensitive2FABurst)
	}

	// Every code that was checked is in the audit log, and it says when the tries were used up.
	lines := a.auditLines()
	if len(lines) != 2 || lines[sensitiveTestOperation+" refused: invalid 2FA code"] != sensitive2FABurst-1 ||
		lines[sensitiveTestOperation+" refused: too many invalid 2FA codes"] != 1 {
		t.Fatalf("audit lines = %v", lines)
	}

	// Now a right code is not checked either. A page that asks whether it needs one still
	// learns that it does.
	a.want("throttled", a.rightCode())
	a.want("required", "")
	if after := a.auditLines(); len(after) != 2 {
		t.Fatalf("an answer without a verdict was put on record: %v", after)
	}
}

// Right codes that arrive together are more than there are tries, but none of them is a guess.
// All of them have to pass, next to wrong ones too, and must not use up a try.
func TestSensitive2FABurstOfRightCodesPassesAll(t *testing.T) {
	a := newSensitiveAccount(t)
	holdUserLookups(t)
	const rightOnes, wrongOnes = 40, 2
	codes := a.wrongCodes(wrongOnes)
	for range rightOnes {
		codes = append(codes, a.rightCode())
	}
	if counts := a.triedTogether(codes); counts["passed"] != rightOnes || counts["invalid"] != wrongOnes {
		t.Fatalf("%d right and %d wrong codes were answered with %v", rightOnes, wrongOnes, counts)
	}
	a.wantTries(sensitive2FABurst - wrongOnes)
}

func TestSensitive2FAMissingCodeIsNoTry(t *testing.T) {
	a := newSensitiveAccount(t)
	if counts := a.triedTogether(make([]string, 60)); counts["required"] != 60 {
		t.Fatalf("60 requests without a code were answered with %v", counts)
	}
	if lines := a.auditLines(); len(lines) != 0 {
		t.Fatalf("a request without a code was put on record: %v", lines)
	}
	a.wantTries(sensitive2FABurst)
	a.want("required", "")
}

// Whoever guesses with a stolen session must not get new tries because the owner is at work.
func TestSensitive2FARightCodeDoesNotForgiveWrongOnes(t *testing.T) {
	a := newSensitiveAccount(t)
	for _, wrong := range a.wrongCodes(sensitive2FABurst) {
		a.want("passed", a.rightCode())
		a.want("invalid", wrong)
	}
	a.want("throttled", a.rightCode())
}

func TestSensitive2FALimitIsPerAccount(t *testing.T) {
	a := newSensitiveAccount(t)
	b := addSensitiveAccount(t)
	a.wantTries(sensitive2FABurst)
	b.want("passed", b.rightCode())
	b.wantTries(sensitive2FABurst)
}

// A database that cannot tell whether a code is right must not cost a try, nor let anyone in.
func TestSensitive2FADatabaseFaultIsNoTry(t *testing.T) {
	a := newSensitiveAccount(t)
	const name = "test:sensitive-fault"
	queries := dbcore.GetDBInstance().Callback().Query()
	for _, code := range []string{a.rightCode(), a.wrongCodes(1)[0]} {
		for lookup, what := range []string{"the account", "the code"} {
			var lookups atomic.Int64
			if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
				if _, user := tx.Statement.Dest.(*models.User); user && lookups.Add(1) == int64(lookup+1) {
					_ = tx.AddError(errors.New("database is locked"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			for range sensitive2FABurst + 1 {
				lookups.Store(0)
				if got := a.try(code); got != "error: database is locked" {
					t.Errorf("a fault while %s was looked up was answered with %q", what, got)
				}
			}
			if err := queries.Remove(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.want("passed", a.rightCode())
	a.wantTries(sensitive2FABurst)
}

// The clock is a fake one, so this is the limit as it is configured.
func TestSensitive2FATriesComeBackOneByOne(t *testing.T) {
	a := newSensitiveAccount(t)
	synctest.Test(t, func(t *testing.T) {
		a := &sensitiveAccount{t: t, uuid: a.uuid, secret: a.secret}
		const refill = sensitive2FARefillSecs * time.Second
		waitFor := func() int {
			t.Helper()
			refusal, ok := Sensitive2FARefusal(VerifySensitive2FACore(a.uuid, a.rightCode(), sensitiveTestIP, sensitiveTestOperation))
			if !ok || refusal.Reason != "throttled" || !strings.Contains(refusal.Error(), fmt.Sprintf("Try again in %d seconds.", refusal.RetryAfter)) {
				t.Fatalf("refusal = %+v", refusal)
			}
			return refusal.RetryAfter
		}

		a.wantTries(sensitive2FABurst)
		if got := waitFor(); got != sensitive2FARefillSecs {
			t.Fatalf("retry after %d seconds, want %d", got, sensitive2FARefillSecs)
		}
		time.Sleep(refill - time.Second/2)
		if got := waitFor(); got != 1 {
			t.Fatalf("half a second before the next try: retry after %d seconds, want 1", got)
		}
		// The owner gets in again after that time, and a guess uses the try up.
		time.Sleep(time.Second)
		a.want("passed", a.rightCode())
		a.wantTries(1)

		time.Sleep(3 * refill)
		a.wantTries(3)
		time.Sleep(24 * time.Hour)
		a.wantTries(sensitive2FABurst)
	})
}

// Every REST endpoint answers a refusal in the same way: its own status for a caller who can
// repeat the request with a code, and 429 with Retry-After for one who has to wait.
func TestSensitive2FARefusalsOverHTTP(t *testing.T) {
	a := newSensitiveAccount(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("uuid", a.uuid) })
	done := 0
	router.POST("/guarded", RequireSensitive2FA(), func(c *gin.Context) { done++ })
	router.POST("/finishing", func(c *gin.Context) {
		if !RespondSensitive2FARefusal(c, VerifySensitive2FA(c)) {
			done++
		}
	})
	send := func(target, code string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, target, nil)
		req.RemoteAddr = sensitiveTestIP + ":34567"
		req.Header.Set("X-2FA-Code", code)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	wrong := a.wrongCodes(sensitive2FABurst)
	for target, status := range map[string]int{"/guarded": http.StatusUnauthorized, "/finishing": http.StatusForbidden} {
		for _, tc := range []struct{ code, body string }{
			{"", `{"status":"error","message":"2FA code is required","data":{"second_factor":"required"}}`},
			{wrong[0], `{"status":"error","message":"Invalid 2FA code","data":{"second_factor":"invalid"}}`},
		} {
			w := send(target, tc.code)
			if w.Code != status || w.Body.String() != tc.body || w.Header().Get("Retry-After") != "" {
				t.Errorf("%s with code %q = %d %s, Retry-After %q", target, tc.code, w.Code, w.Body.String(), w.Header().Get("Retry-After"))
			}
		}
	}
	if done != 0 {
		t.Fatalf("%d refused requests were carried out", done)
	}
	for i, target := range []string{"/guarded", "/finishing"} {
		if w := send(target, a.rightCode()); w.Code != http.StatusOK || done != i+1 {
			t.Fatalf("%s with a right code = %d %s", target, w.Code, w.Body.String())
		}
	}
	for _, code := range wrong[2:] {
		send("/guarded", code)
	}

	for _, target := range []string{"/guarded", "/finishing"} {
		w := send(target, a.rightCode())
		var answer struct {
			Status, Message string
			Data            Sensitive2FAError
		}
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		seconds := answer.Data.RetryAfter
		if w.Code != http.StatusTooManyRequests || answer.Status != "error" || answer.Data.Reason != "throttled" ||
			seconds < 1 || seconds > sensitive2FARefillSecs || w.Header().Get("Retry-After") != strconv.Itoa(seconds) ||
			answer.Message != fmt.Sprintf("Too many 2FA attempts. Try again in %d seconds.", seconds) {
			t.Errorf("%s without a try left = %d %s, Retry-After %q", target, w.Code, w.Body.String(), w.Header().Get("Retry-After"))
		}
	}
	if done != 2 {
		t.Fatalf("a request without a try left was carried out")
	}

	// The audit log names the route, not what was sent.
	lines := a.auditLines()
	if len(lines) != 3 || lines["POST /guarded refused: invalid 2FA code"] != sensitive2FABurst-2 ||
		lines["POST /finishing refused: invalid 2FA code"] != 1 ||
		lines["POST /guarded refused: too many invalid 2FA codes"] != 1 {
		t.Fatalf("audit lines = %v", lines)
	}

	// What is not a refusal is left to the caller.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	if RespondSensitive2FARefusal(c, errors.New("disk is full")) || c.Writer.Written() {
		t.Error("another error was answered as a refusal")
	}
}
