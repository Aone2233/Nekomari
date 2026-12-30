package public

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aone2233/nekomari/database/accounts"
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/secretcmp"
	"github.com/Aone2233/nekomari/utils"
	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/Aone2233/nekomari/web/api"
	"github.com/Aone2233/nekomari/web/oauth"
	"github.com/Aone2233/nekomari/web/oauth/factory"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The second factor of a provider sign-in.
//
// A provider proves who is signing in, which is never a second factor. For an account
// with 2FA the callback therefore creates no session. It starts a challenge, gives the
// browser its token in a cookie and redirects to the panel's page for the code. The
// page posts the code to this endpoint, and the browser adds the cookie.
//
// The token is in a cookie because a URL ends up in the browser history, in access logs
// and in Referer headers. The page itself has no use for the token, so the cookie is
// HttpOnly, and its path keeps it off every other request. SameSite=Lax keeps it off a
// POST that another site triggers.
//
// Challenges are kept in memory, like the authorization states before them. After a
// restart the user signs in again.
const (
	oauthChallengePath   = "/api/oauth/2fa"
	oauthChallengeCookie = "oauth_2fa"
	// oauthChallengePage is below /admin because an installed theme replaces the public
	// pages and would not have this one.
	oauthChallengePage = "/admin/oauth-2fa"

	oauthChallengeTTL      = 5 * time.Minute
	oauthChallengeAttempts = 5
	// An account can have this many sign-ins waiting, for example on two devices. One
	// more ends its oldest, so nobody can push out the challenge of another account,
	// and the limit on accounts bounds the list.
	oauthChallengesPerUser = 3
)

// oauthChallenge is a sign-in that a provider has vouched for and that lacks its code.
type oauthChallenge struct {
	token    string
	user     string
	ssoID    string
	provider factory.IOidcProvider
	expires  time.Time
	attempts int
}

// stands reports whether the provider's word still counts. An administrator who turns
// OAuth off, changes the provider or unbinds the account ends the sign-ins that are
// under way as well.
func (ch oauthChallenge) stands(user models.User) bool {
	enabled, err := config.GetAs[bool](config.OAuthEnabledKey, false)
	return err == nil && enabled &&
		ch.provider == oauth.CurrentProvider() &&
		ch.ssoID == user.SSOID && user.TwoFactor != ""
}

// oauthChallenges holds the pending challenges, newest first. The zero value is ready
// for use.
type oauthChallenges struct {
	mu      sync.Mutex
	pending []*oauthChallenge
}

var pendingOAuthChallenges = &oauthChallenges{}

// issue starts a challenge for an account and returns its token.
func (s *oauthChallenges) issue(user models.User, provider factory.IOidcProvider, now time.Time) (string, error) {
	token := utils.GenerateRandomString(32)
	if token == "" {
		return "", errors.New("no random token available")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	pending := []*oauthChallenge{{
		token: token, user: user.UUID, ssoID: user.SSOID, provider: provider, expires: now.Add(oauthChallengeTTL),
	}}
	sameUser := 1
	for _, challenge := range s.pending {
		if !now.Before(challenge.expires) {
			continue
		}
		if challenge.user == user.UUID {
			if sameUser == oauthChallengesPerUser {
				continue
			}
			sameUser++
		}
		pending = append(pending, challenge)
	}
	s.pending = pending
	return token, nil
}

// lookup returns the challenge with this token while it can be answered, or nil. It
// compares every entry, and each in constant time, so that how long it takes says
// nothing about a token. The caller holds mu.
func (s *oauthChallenges) lookup(token string, now time.Time) *oauthChallenge {
	var found *oauthChallenge
	for _, challenge := range s.pending {
		if secretcmp.Equal(challenge.token, token) && now.Before(challenge.expires) {
			found = challenge
		}
	}
	return found
}

func (s *oauthChallenges) find(token string, now time.Time) (oauthChallenge, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	challenge := s.lookup(token, now)
	if challenge == nil {
		return oauthChallenge{}, false
	}
	return *challenge, true
}

// attempt counts an answer before it is checked, so that answers sent at the same time
// cannot share one attempt. It returns how many are left after this one.
func (s *oauthChallenges) attempt(token string, now time.Time) (left int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	challenge := s.lookup(token, now)
	if challenge == nil || challenge.attempts >= oauthChallengeAttempts {
		return 0, false
	}
	challenge.attempts++
	return oauthChallengeAttempts - challenge.attempts, true
}

// take ends a challenge. Of any number of callers with the same token, one gets true.
func (s *oauthChallenges) take(token string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	challenge := s.lookup(token, now)
	if challenge == nil {
		return false
	}
	s.pending = slices.DeleteFunc(s.pending, func(other *oauthChallenge) bool { return other == challenge })
	return true
}

func setOAuthChallengeCookie(c *gin.Context, token string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     oauthChallengeCookie,
		Value:    token,
		Path:     oauthChallengePath,
		MaxAge:   maxAge,
		Secure:   utils.GetScheme(c) == "https",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// startOAuthChallenge answers the callback of an account with 2FA in place of a session.
func startOAuthChallenge(c *gin.Context, user models.User, provider factory.IOidcProvider) {
	token, err := pendingOAuthChallenges.issue(user, provider, time.Now())
	if err != nil {
		logger.Errorf("oauth", "Failed to start the second factor of a sign-in: %v", err)
		api.RespondError(c, http.StatusInternalServerError, "Failed to start the 2FA step")
		return
	}
	setOAuthChallengeCookie(c, token, int(oauthChallengeTTL.Seconds()))
	c.Redirect(http.StatusFound, oauthChallengePage)
}

// GET /api/oauth/2fa tells the page whether this browser has a sign-in to finish, for
// how long, and where to go from here. It does not name the account.
func oauthChallengeStatus(c *gin.Context, landing string) {
	token, _ := c.Cookie(oauthChallengeCookie)
	now := time.Now()
	challenge, pending := pendingOAuthChallenges.find(token, now)
	expiresIn := 0
	if pending {
		expiresIn = int(math.Ceil(challenge.expires.Sub(now).Seconds()))
	}
	api.RespondSuccess(c, gin.H{"pending": pending, "expires_in": expiresIn, "next": landing})
}

// POST /api/oauth/2fa finishes a provider sign-in with the code of the second factor.
func answerOAuthChallenge(c *gin.Context, landing string) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	var body struct {
		Code string `json:"2fa_code"`
	}
	if err := json.NewDecoder(c.Request.Body).Decode(&body); err != nil {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	code := strings.TrimSpace(body.Code)
	if code == "" {
		api.RespondError(c, http.StatusBadRequest, "2FA code is required")
		return
	}

	token, _ := c.Cookie(oauthChallengeCookie)
	challenge, ok := pendingOAuthChallenges.find(token, time.Now())
	if !ok {
		refuseOAuthChallenge(c)
		return
	}
	user, err := accounts.GetUserByUUID(challenge.user)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		failOAuthChallenge(c, err)
		return
	}
	if err != nil || !challenge.stands(user) {
		pendingOAuthChallenges.take(token, time.Now())
		refuseOAuthChallenge(c)
		return
	}

	// This spends the budget of the login form, so it is no second way to guess codes.
	ip, account := c.ClientIP(), loginAccountKey(user.Username)
	if allowed, retryAfter := defaultLoginLimiter.Reserve(ip, account, time.Now()); !allowed {
		c.Header("Retry-After", strconv.Itoa(retryAfterSeconds(retryAfter)))
		refuseOAuthCode(c, http.StatusTooManyRequests, "Too many login attempts. Try again later.", "login_throttled", true)
		return
	}
	left, ok := pendingOAuthChallenges.attempt(token, time.Now())
	if !ok {
		defaultLoginLimiter.Refund(ip, account)
		refuseOAuthChallenge(c)
		return
	}
	valid, err := accounts.Verify2Fa(user.UUID, code)
	if err != nil {
		defaultLoginLimiter.Refund(ip, account)
		failOAuthChallenge(c, err)
		return
	}
	if !valid && left > 0 {
		auditlog.Log(ip, user.UUID, "OAuth login refused: invalid 2FA code", "warn")
		refuseOAuthCode(c, http.StatusUnauthorized, "Invalid 2FA code", "oauth_2fa_invalid", true)
		return
	}
	if !valid {
		auditlog.Log(ip, user.UUID, "OAuth login refused: too many invalid 2FA codes", "warn")
		pendingOAuthChallenges.take(token, time.Now())
		setOAuthChallengeCookie(c, "", -1)
		refuseOAuthCode(c, http.StatusUnauthorized, "Too many invalid 2FA codes. Sign in again.", "oauth_2fa_attempts", false)
		return
	}

	defaultLoginLimiter.Refund(ip, account)
	// Several requests can get this far with one challenge. Only one can take it, and
	// only that one creates a session.
	if !pendingOAuthChallenges.take(token, time.Now()) {
		refuseOAuthChallenge(c)
		return
	}
	defaultLoginLimiter.Reset(account)
	setOAuthChallengeCookie(c, "", -1)
	session, err := accounts.CreateSession(user.UUID, sessionCookieMaxAge, c.Request.UserAgent(), ip, "oauth")
	if err != nil {
		logger.Errorf("oauth", "Failed to create a session after the second factor: %v", err)
		refuseOAuthCode(c, http.StatusInternalServerError, "Failed to create session", "", false)
		return
	}
	setSessionCookie(c, session, sessionCookieMaxAge)
	auditlog.Log(ip, user.UUID, "logged in (OAuth, 2FA)", "login")
	api.RespondSuccess(c, gin.H{"next": landing})
}

// refuseOAuthCode answers a code that did not lead to a session. pending tells the page
// whether another code can still finish this sign-in or whether it has to start again.
func refuseOAuthCode(c *gin.Context, status int, message, errorKey string, pending bool) {
	data := gin.H{"pending": pending}
	if errorKey != "" {
		data["error_key"] = errorKey
	}
	api.Respond(c, status, "error", message, data)
}

// refuseOAuthChallenge answers for a sign-in that no code can finish: its token is
// missing, forged, expired or used, or the sign-in no longer stands. It does not say
// which.
func refuseOAuthChallenge(c *gin.Context) {
	setOAuthChallengeCookie(c, "", -1)
	refuseOAuthCode(c, http.StatusUnauthorized, "This sign-in has expired. Sign in again.", "oauth_2fa_expired", false)
}

// failOAuthChallenge reports a fault of the panel. The challenge stays, because the
// code has not been judged.
func failOAuthChallenge(c *gin.Context, err error) {
	logger.Errorf("oauth", "Failed to check the second factor of a sign-in: %v", err)
	refuseOAuthCode(c, http.StatusInternalServerError, "Failed to check the 2FA code. Try again.", "", true)
}
