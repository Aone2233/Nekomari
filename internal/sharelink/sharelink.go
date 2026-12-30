// Package sharelink checks the key of the temporary share link, which lets anybody who has it
// use a private site until it expires.
//
// The key arrives in the link itself, and afterwards in a cookie with every request and on two
// WebSockets. All of them are checked here, so there is one limit for all of them.
package sharelink

import (
	"time"

	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/internal/attempts"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/secretcmp"
)

// KeyName is the name of the key in the query of the link, and of the cookie that keeps it.
const KeyName = "temp_key"

const (
	keySetting    = "tempory_share_token"
	expirySetting = "tempory_share_token_expire_at"
)

var limit = attempts.NewSharedSecret()

// RefusedError is what a key gets that does not open the site. It is also the data of the
// answer over JSON-RPC.
type RefusedError struct {
	// RetryAfter is how many seconds the caller has to wait, because too many wrong keys came
	// from its address. It is 0 for a key that is missing, wrong or expired, and for any key
	// when there is no link. Which of these it was is not for the caller to know.
	RetryAfter int `json:"retry_after,omitempty"`
}

func (e *RefusedError) Error() string {
	if e.RetryAfter > 0 {
		return "Too many invalid share link keys. Try again later."
	}
	return "Invalid share link key"
}

// Check judges a key that came from address and returns when it expires. The error is a
// *RefusedError, or that of the settings if they could not be read.
func Check(address, key string) (expires time.Time, err error) {
	if key == "" {
		return time.Time{}, &RefusedError{}
	}
	verdict, err := limit.Check(address, key, func() (right bool, err error) {
		expires, err = lookup(key)
		return !expires.IsZero(), err
	})
	switch {
	case err != nil:
		return time.Time{}, err
	case verdict.Right:
		return expires, nil
	case verdict.RetryAfter > 0:
		return time.Time{}, &RefusedError{RetryAfter: attempts.Seconds(verdict.RetryAfter)}
	}
	// Browsers keep the key of a link that has expired, so a wrong one is an ordinary sight.
	// An address that has used up its tries is not.
	if verdict.Last && limit.MayLog() {
		auditlog.Log(address, "", "share link refused: too many invalid keys", "warn")
	}
	return time.Time{}, &RefusedError{}
}

// Recheck judges a key again that Check has let in for the same request or connection. The link
// may have ended since. This is no guess, so it needs no try, and the wrong keys of others at
// the same address cannot end a connection.
func Recheck(key string) error {
	expires, err := lookup(key)
	if err == nil && expires.IsZero() {
		return &RefusedError{}
	}
	return err
}

// lookup returns when key expires, or the zero time if it does not open the site.
func lookup(key string) (expires time.Time, err error) {
	expiry, err := config.GetAs[int64](expirySetting, 0)
	if err != nil {
		return time.Time{}, err
	}
	current, err := config.GetAs[string](keySetting, "")
	if err != nil {
		return time.Time{}, err
	}
	if current == "" || !secretcmp.Equal(key, current) || expiry < time.Now().Unix() {
		return time.Time{}, nil
	}
	return time.Unix(expiry, 0), nil
}
