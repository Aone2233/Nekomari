package accounts

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"gorm.io/gorm"
)

// Both caches are bounded by eviction rather than by clearing. clear() threw away
// every live entry at once: one full session cache turned into a full miss for
// every logged-in user, so the next burst of requests each ran its own SELECT, and
// one full activity map lost the once-per-minute coalescing for every token at
// once, so the next burst each wrote its own UPDATE.
const (
	sessionCacheMaxEntries          = 4096
	sessionActivityMaxEntries       = 4096
	sessionActivityCoalesceInterval = time.Minute
	// sessionNegativeCacheTTL 是「这个 token 没有对应会话」的缓存时长。它比正缓存
	// （30 秒）短：一条刚建好的会话不该被一个陈旧的否定答案挡住。
	sessionNegativeCacheTTL = 10 * time.Second
)

type cachedSession struct {
	record models.Session
	// userRole carries `users.role` from the same JOIN that resolves the session,
	// so the request path gets the tier without a second query. Cached with the
	// record for the same reason: it belongs to the row the JOIN returned.
	userRole string
	until    time.Time
	// valid 区分「查到了这个会话」与「查过、没有」：负缓存要能返回
	// gorm.ErrRecordNotFound，而不是一个零值 Session 加 nil error。
	valid bool
}

var sessionCache = struct {
	sync.Mutex
	userRevision uint64
	entries      map[string]cachedSession
}{}
var sessionActivity = struct {
	sync.Mutex
	times map[string]time.Time
}{times: make(map[string]time.Time)}

// sessionRevocations counts what forgetSession and forgetAllSessions took away.
var sessionRevocations atomic.Uint64

// sessionEpoch identifies the state of sessions and accounts an answer was read
// from. While it stays the same, no session was revoked and no account written.
// Code that takes access away moves it once the change is committed; code that
// relies on an answer reads it before looking the session up.
type sessionEpoch struct{ revocations, users uint64 }

func currentSessionEpoch() sessionEpoch {
	return sessionEpoch{revocations: sessionRevocations.Load(), users: dbcache.Revision("users")}
}

// sessionAnswer is what a lookup found and the epoch it was read in.
type sessionAnswer struct {
	cachedSession
	epoch sessionEpoch
}

func loadSession(token string) (sessionAnswer, error) {
	db := dbcore.GetDBInstance()

	now := time.Now()
	epoch := currentSessionEpoch()
	sessionCache.Lock()
	// Only the users revision empties the cache, because the cached record is a
	// JOIN against users: a deleted or rewritten account must stop resolving.
	//
	// The sessions revision deliberately does NOT. Every coalesced activity UPDATE
	// (touchSession, at most one per token per minute) bumps it, so keying the cache
	// on it wiped all 4096 entries about once a minute and made the next request of
	// every logged-in user run its own SELECT — the cache undoing itself. Revocation
	// invalidates explicitly instead: the session writers in this package call
	// forgetSession / forgetAllSessions.
	userRevision := dbcache.Revision("users")
	if sessionCache.entries == nil || sessionCache.userRevision != userRevision {
		sessionCache.entries = make(map[string]cachedSession)
		sessionCache.userRevision = userRevision
	}
	if entry, ok := sessionCache.entries[token]; ok && now.Before(entry.until) {
		sessionCache.Unlock()
		if entry.valid {
			return sessionAnswer{entry, epoch}, nil
		}
		return sessionAnswer{entry, epoch}, gorm.ErrRecordNotFound
	}
	sessionCache.Unlock()

	// 查询在锁外进行。以前这条 JOIN 是在那把全局锁里跑的，而 token 完全由调用方
	// 控制（任意 session_token cookie，见 web/api/principal.go），于是一串伪造或
	// 过期的 cookie 会让每条请求都查一次库，并且把所有其它会话查找串行化在它后面。
	// `users.role` rides along on the JOIN the lookup already performs; a separate
	// SELECT to read it would be a second query on every authenticated request.
	// `First` (not `Scan`) so this stays on the normal Query path, where the
	// query-count assertions and DBStats already look.
	var joined struct {
		models.Session
		UserRole string `gorm:"column:user_role"`
	}
	err := db.Model(&models.Session{}).
		Select("sessions.*, users.role AS user_role").
		Joins("JOIN users ON users.uuid = sessions.uuid").
		Where("sessions.session = ?", token).
		First(&joined).Error
	var entry cachedSession
	switch {
	case err == nil:
		entry = cachedSession{record: joined.Session, userRole: joined.UserRole, until: now.Add(30 * time.Second), valid: true}
	case errors.Is(err, gorm.ErrRecordNotFound):
		// 负缓存。「没有这个会话」和「有这个会话」一样值得记住：没有它，洪泛伪造
		// cookie 的每一条请求都会落到数据库上。TTL 比正缓存短，这样一条刚刚建好的
		// 会话不会被一个陈旧的否定答案挡住。
		entry = cachedSession{until: now.Add(sessionNegativeCacheTTL)}
	default:
		// The query failed, so there is no answer to keep.
		return sessionAnswer{}, err
	}

	sessionCache.Lock()
	defer sessionCache.Unlock()
	// A revocation or an account write that finished while the query ran has already
	// cleaned the cache, and the row may be older than it. This caller asked before
	// the change and may still use the row. Storing it would give it to everyone who
	// asks afterwards, for as long as the entry lives.
	if currentSessionEpoch() == epoch {
		pruneSessionCacheLocked(now)
		sessionCache.entries[token] = entry
	}
	return sessionAnswer{entry, epoch}, err
}

// forgetSession drops one cached session so a revocation takes effect immediately.
// deleted says whether its row was still there. A logout needs no login and can
// name any session, so one that takes nothing away must not move the epoch: a flood
// of them would keep every other lookup from being cached.
func forgetSession(token string, deleted bool) {
	sessionCache.Lock()
	defer sessionCache.Unlock()
	if deleted || sessionCache.entries[token].valid {
		sessionRevocations.Add(1)
	}
	delete(sessionCache.entries, token)
}

// forgetAllSessions drops the whole cache, for the bulk revocations. A nil map is
// recreated by the next loadSession.
func forgetAllSessions() {
	sessionCache.Lock()
	defer sessionCache.Unlock()
	sessionRevocations.Add(1)
	sessionCache.entries = nil
}

// pruneSessionCacheLocked makes room for one entry. Expired entries go first;
// only if the cache is still full of live entries does it drop the entries that
// expire soonest, which are the ones closest to being reloaded anyway.
func pruneSessionCacheLocked(now time.Time) {
	if len(sessionCache.entries) < sessionCacheMaxEntries {
		return
	}
	for token, entry := range sessionCache.entries {
		if !now.Before(entry.until) {
			delete(sessionCache.entries, token)
		}
	}
	for len(sessionCache.entries) >= sessionCacheMaxEntries {
		oldestToken := ""
		var oldestUntil time.Time
		for token, entry := range sessionCache.entries {
			if oldestToken == "" || entry.until.Before(oldestUntil) {
				oldestToken, oldestUntil = token, entry.until
			}
		}
		if oldestToken == "" {
			return
		}
		delete(sessionCache.entries, oldestToken)
	}
}

func touchSession(token, useragent, ip string) error {
	now := time.Now().UTC()
	sessionActivity.Lock()
	if last := sessionActivity.times[token]; now.Sub(last) < sessionActivityCoalesceInterval {
		sessionActivity.Unlock()
		return nil
	}
	pruneSessionActivityLocked(now)
	sessionActivity.times[token] = now
	sessionActivity.Unlock()
	err := dbcore.GetDBInstance().Model(&models.Session{}).Where("session = ?", token).Updates(map[string]interface{}{
		"latest_online": now, "latest_user_agent": useragent, "latest_ip": ip,
	}).Error
	if err != nil {
		sessionActivity.Lock()
		delete(sessionActivity.times, token)
		sessionActivity.Unlock()
	}
	return err
}

// pruneSessionActivityLocked makes room for one timestamp. Entries older than the
// coalescing interval are free to drop: their next request writes an UPDATE either
// way. Only a genuinely oversized set of *active* tokens falls back to dropping
// the oldest timestamps.
func pruneSessionActivityLocked(now time.Time) {
	if len(sessionActivity.times) < sessionActivityMaxEntries {
		return
	}
	cutoff := now.Add(-sessionActivityCoalesceInterval)
	for token, last := range sessionActivity.times {
		if last.Before(cutoff) {
			delete(sessionActivity.times, token)
		}
	}
	for len(sessionActivity.times) >= sessionActivityMaxEntries {
		oldestToken := ""
		var oldestSeen time.Time
		for token, last := range sessionActivity.times {
			if oldestToken == "" || last.Before(oldestSeen) {
				oldestToken, oldestSeen = token, last
			}
		}
		if oldestToken == "" {
			return
		}
		delete(sessionActivity.times, oldestToken)
	}
}
