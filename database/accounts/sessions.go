package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	messageevent "github.com/Aone2233/nekomari/database/models/messageEvent"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/utils"
	"github.com/Aone2233/nekomari/utils/geoip"
	"github.com/Aone2233/nekomari/utils/messageSender"
	"github.com/Aone2233/nekomari/utils/notifier"
	"gorm.io/gorm"
)

var errSessionExpired = errors.New("session expired")

// GetAllSessions 获取所有会话
func GetAllSessions() (sessions []models.Session, err error) {
	db := dbcore.GetDBInstance()
	err = db.Find(&sessions).Error
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

// SessionSummary is one login as the panel lists it. ID stands in for the token: the
// list shows every account's sessions, and a token signs in as the account it is for.
type SessionSummary struct {
	UUID            string    `json:"uuid"`
	ID              string    `json:"session"`
	UserAgent       string    `json:"user_agent"`
	Ip              string    `json:"ip"`
	LoginMethod     string    `json:"login_method"`
	LatestOnline    time.Time `json:"latest_online"`
	LatestUserAgent string    `json:"latest_user_agent"`
	LatestIp        string    `json:"latest_ip"`
	Expires         time.Time `json:"expires"`
	CreatedAt       time.Time `json:"created_at"`
}

// SessionID names a session without revealing its token: a one-way digest that stays
// the same for as long as the session lives. The prefix keeps it apart from any other
// hash of a token. No token has no ID.
func SessionID(token string) string {
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("nekomari-session-id:" + token))
	return hex.EncodeToString(sum[:16])
}

// ListSessions returns every login for display, each under its SessionID.
func ListSessions() ([]SessionSummary, error) {
	sessions, err := GetAllSessions()
	if err != nil {
		return nil, err
	}
	out := make([]SessionSummary, 0, len(sessions))
	for _, s := range sessions {
		out = append(out, SessionSummary{
			UUID:            s.UUID,
			ID:              SessionID(s.Session),
			UserAgent:       s.UserAgent,
			Ip:              s.Ip,
			LoginMethod:     s.LoginMethod,
			LatestOnline:    s.LatestOnline,
			LatestUserAgent: s.LatestUserAgent,
			LatestIp:        s.LatestIp,
			Expires:         s.Expires,
			CreatedAt:       s.CreatedAt,
		})
	}
	return out, nil
}

// CreateSession 创建新会话
func CreateSession(uuid string, expires int, userAgent, ip, login_method string) (string, error) {
	db := dbcore.GetDBInstance()
	session := utils.GenerateRandomString(32)

	sessionRecord := models.Session{
		UUID:         uuid,
		Session:      session,
		Expires:      time.Now().UTC().Add(time.Duration(expires) * time.Second),
		UserAgent:    userAgent,
		Ip:           ip,
		LoginMethod:  login_method,
		LatestOnline: time.Now().UTC(),
	}
	if err := db.Create(&sessionRecord).Error; err != nil {
		return "", err
	}
	// The fallback is the default of the panel, see config.Settings: GetAs saves it when there is no
	// setting. When the setting cannot be read, a message too many is better than none.
	loginNotification, _ := config.GetAs[bool](config.LoginNotificationKey, true)
	if loginNotification && hasNotificationMethod() {
		notifier.StartBackground(func(context.Context) {
			ipAddr := net.ParseIP(ip)
			ipinfo, _ := geoip.GetGeoInfo(ipAddr)
			loc := "unknown"
			if ipinfo != nil && ipinfo.Name != "" {
				loc = ipinfo.Name
			}
			_ = messageSender.SendNotification(models.EventMessage{
				Event:   messageevent.Login,
				Time:    time.Now().UTC(),
				Message: fmt.Sprintf("%s: %s (%s)\n%s", login_method, ip, loc, userAgent),
				Emoji:   "🔑",
			})
		})
	}
	return session, nil
}

// hasNotificationMethod reports whether a message has somewhere to go. Without a method, a login
// would look its address up for nothing and leave a failed message in the audit log.
func hasNotificationMethod() bool {
	method, err := config.GetAs[string](config.NotificationMethodKey, "none")
	return err != nil || (method != "" && method != "none")
}

// GetSession 根据会话 ID 获取 UUID
func GetSession(session string) (uuid string, err error) {
	answer, err := loadSession(session)
	if err != nil {
		return "", err
	}

	if time.Now().UTC().After(answer.record.Expires) {
		// 会话已过期，删除它
		_ = DeleteSession(session)
		return "", errSessionExpired
	}

	return answer.record.UUID, nil
}

// SessionPrincipal is one authenticated request's identity: the account and the
// tier it holds right now.
//
// It exists so the request path can answer "who is this and what may they do"
// without a second query. loadSession already JOINs `users` (so a deleted
// account stops resolving immediately), and the role is one more column on that
// same JOIN; fetching the account separately per request would be a new query on
// every authenticated call for data the session lookup had already touched.
type SessionPrincipal struct {
	UUID string
	Role string

	// What the answer rests on; see Current.
	epoch sessionEpoch
	until time.Time
}

// Current reports whether GetSessionPrincipal would still give this answer. A
// connection that stays open can check that before every message instead of looking
// its session up again: it takes no lock and runs no query.
//
// The answer ends with the first revocation or account write, whoever it concerns,
// and with the session itself. It also ends with the cached row it came from, so
// keeping it does not add to the 30 seconds for which a change made by another
// process can go unnoticed. The zero value is never current.
func (p SessionPrincipal) Current() bool {
	return time.Now().Before(p.until) && p.epoch == currentSessionEpoch()
}

// GetSessionPrincipal resolves a token to its account and effective role.
//
// "There is no such session" is an answer too. The principal that comes with that
// error names nobody, but it can be Current.
func GetSessionPrincipal(session string) (SessionPrincipal, error) {
	answer, err := loadSession(session)
	principal := SessionPrincipal{epoch: answer.epoch, until: answer.until}
	if err != nil {
		return principal, err
	}
	if time.Now().UTC().After(answer.record.Expires) {
		_ = DeleteSession(session)
		return SessionPrincipal{}, errSessionExpired
	}
	if answer.record.Expires.Before(principal.until) {
		principal.until = answer.record.Expires
	}
	principal.UUID = answer.record.UUID
	// An empty role means the row predates roles and could do everything;
	// EffectiveRole is the single place that decides so.
	principal.Role = models.User{Role: answer.userRole}.EffectiveRole()
	return principal, nil
}

func GetUserBySession(session string) (models.User, error) {
	uuid, err := GetSession(session)
	if err != nil {
		return models.User{}, err
	}
	return GetUserByUUID(uuid)
}

// DeleteSession 删除指定会话
func DeleteSession(session string) (err error) {
	_, err = deleteSession(session)
	return err
}

// deleteSession also reports whether the session was still there.
func deleteSession(session string) (deleted bool, err error) {
	db := dbcore.GetDBInstance()
	result := db.Where("session = ?", session).Delete(&models.Session{})
	if result.Error != nil {
		return false, result.Error
	}
	deleted = result.RowsAffected > 0
	forgetSession(session, deleted)
	return deleted, nil
}

// EndSession is the logout of whoever holds the token. It returns the account whose session
// has ended. A logout needs no login, so the token can be anything: one that signs nobody in
// ends nothing, which is an empty account and no error.
//
// The lookup comes first because it remembers unknown tokens for a while. A DELETE takes the
// write lock of the database for every one of them.
//
// Logouts of the same session can arrive together. Only the one that deleted it gets the
// account, so that one session does not end several times in the audit log.
func EndSession(token string) (uuid string, err error) {
	if token == "" {
		return "", nil
	}
	uuid, err = GetSession(token)
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, errSessionExpired) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	deleted, err := deleteSession(token)
	if err != nil || !deleted {
		return "", err
	}
	return uuid, nil
}

// DeleteSessionByID ends the session that ListSessions shows under this ID. Any other
// value, a token included, is gorm.ErrRecordNotFound: a caller must not be told that a
// session ended while it still works.
func DeleteSessionByID(id string) error {
	var tokens []string
	if err := dbcore.GetDBInstance().Model(&models.Session{}).Pluck("session", &tokens).Error; err != nil {
		return err
	}
	for _, token := range tokens {
		if SessionID(token) == id {
			return DeleteSession(token)
		}
	}
	return gorm.ErrRecordNotFound
}

func DeleteAllSessions() error {
	db := dbcore.GetDBInstance()
	result := db.Where("1 = 1").Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}
	forgetAllSessions()
	return nil
}

// DeleteOtherSessions revokes every session of one account except keep. Replacing
// a second factor is an account-security change, so anyone else holding a session
// for that account must re-authenticate; the caller's own session survives so the
// change does not log the operator out of the page that made it.
func DeleteOtherSessions(uuid, keep string) error {
	db := dbcore.GetDBInstance()
	result := db.Where("uuid = ? AND session != ?", uuid, keep).Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}
	forgetAllSessions()
	return nil
}

func UpdateLatest(session, useragent, ip string) error {
	return touchSession(session, useragent, ip)
}

func RemoveExpiredSessions() error {
	db := dbcore.GetDBInstance()
	result := db.Where("expires < ?", time.Now().UTC()).Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}
	forgetAllSessions()
	return nil
}
