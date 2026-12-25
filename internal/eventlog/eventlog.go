// Package eventlog records node lifecycle facts as rows in the events table.
//
// The rule this package exists to keep: absence of evidence is not evidence. A node that has never
// reported a boot identity is not a node that rebooted, and a probe that came back with no address
// is not an address change -- so both comparisons require two known values before they record
// anything. The metric store applies the same rule to traffic accounting (see bootChanged in
// internal/metricstore); it is restated here because these rows are read by an operator, and a
// plausible-looking false row is worse than a missing one.
//
// The shape follows ruanun/simple-server-status (极简探针): one table for every kind, instant
// events carrying ended_at == started_at, a detail blob per kind, and a retention window rather
// than an ever-growing history. What is deliberately NOT copied is its streaming of event changes
// to subscribers: the panel already has a WebSocket hub for reports, and a second push path would
// be a second thing to keep consistent.
package eventlog

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"gorm.io/gorm"
)

// Kinds recorded today. Lowercase, because they travel in JSON to the frontend and in filters.
const (
	// KindReboot is a boot identity the node had not reported before.
	KindReboot = "reboot"
	// KindIPChange is a public address that differs from the one the panel had stored.
	KindIPChange = "ip_change"
)

// Retention is how long an event stays readable. Ninety days is the window
// ruanun/simple-server-status keeps: these rows are an operator timeline, not billing evidence,
// and three months is long enough to answer "did this box reboot during the outage" without
// making every query scan the whole history.
const Retention = 90 * 24 * time.Hour

// Rebooted reports whether two boot identities are both known and different.
//
// An empty identity is *unknown*, not a value: older agents do not send one, and the panel must
// not read the transition from "no evidence" to "evidence" as a reboot.
func Rebooted(previous, current string) bool {
	return previous != "" && current != "" && previous != current
}

// RebootConfirmed reports whether an identity change may be recorded as a reboot, given how long
// the identity being replaced had been held.
//
// Rebooted alone says both values are known and different, which is necessary and not sufficient: two
// reporters behind one node UUID alternate identities every few seconds, and an unbounded rule turns
// that into a reboot per report -- measured on 2026-12-24, 32 rows in eleven minutes for one node,
// off identities two and three seconds old. held is how long previous had been the stored identity; a
// replacement counts only once the identity it replaces has been stable for hold.
//
// A negative held means the panel never recorded when the stored identity began, which happens only
// for rows written before it kept one. Those are treated as satisfied: admitting one flap at upgrade
// is cheaper than silently dropping a real reboot, and every identity compared afterwards has a
// recorded duration.
func RebootConfirmed(previous, current string, held, hold time.Duration) bool {
	if !Rebooted(previous, current) {
		return false
	}
	if held < 0 || hold <= 0 {
		return true
	}
	return held >= hold
}

// Link is a node's public addresses at one moment. An empty field means the family was not
// probed that round, which is why it is never compared.
type Link struct {
	IPv4 string
	IPv6 string
}

// IPChanges returns the families whose address changed, keyed "ipv4"/"ipv6" with [old, new].
// Same rule as Rebooted: a missing side is unknown, not a change.
func IPChanges(previous, current Link) map[string][2]string {
	changes := map[string][2]string{}
	for _, family := range []struct {
		key      string
		old, new string
	}{
		{"ipv4", previous.IPv4, current.IPv4},
		{"ipv6", previous.IPv6, current.IPv6},
	} {
		if family.old == "" || family.new == "" || family.old == family.new {
			continue
		}
		changes[family.key] = [2]string{family.old, family.new}
	}
	return changes
}

// Record writes one instant event: it started and ended at at, which is what makes an instant row
// distinguishable from a still-open interval by the same predicate (ended_at IS NULL).
func Record(ctx context.Context, db *gorm.DB, clientUUID, kind string, at time.Time, detail any) error {
	if clientUUID == "" || kind == "" {
		return fmt.Errorf("event needs a client and a kind")
	}
	if at.IsZero() {
		return fmt.Errorf("event needs a timestamp")
	}
	at = at.UTC()
	encoded := ""
	if detail != nil {
		raw, err := json.Marshal(detail)
		if err != nil {
			return fmt.Errorf("encode event detail: %w", err)
		}
		encoded = string(raw)
	}
	ended := at
	event := models.Event{
		ClientUUID: clientUUID,
		Kind:       kind,
		StartedAt:  at,
		EndedAt:    &ended,
		Detail:     encoded,
	}
	if err := db.WithContext(ctx).Create(&event).Error; err != nil {
		return fmt.Errorf("record %s event: %w", kind, err)
	}
	return nil
}

// Filter selects events for a read path. Zero values mean "no constraint" except Limit.
type Filter struct {
	ClientUUID string
	Kind       string
	Since      time.Time
	Limit      int
	Offset     int
}

// List returns events newest first, plus the total matching the filter.
func List(ctx context.Context, db *gorm.DB, f Filter) ([]models.Event, int64, error) {
	query := db.WithContext(ctx).Model(&models.Event{})
	if f.ClientUUID != "" {
		query = query.Where("client_uuid = ?", f.ClientUUID)
	}
	if f.Kind != "" {
		query = query.Where("kind = ?", f.Kind)
	}
	if !f.Since.IsZero() {
		query = query.Where("started_at >= ?", f.Since.UTC())
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	events := []models.Event{}
	err := query.Order("started_at DESC").Order("id DESC").
		Limit(f.Limit).Offset(f.Offset).Find(&events).Error
	if err != nil {
		return nil, 0, err
	}
	return events, total, nil
}

// Prune deletes events that ended before the retention window. Open intervals are kept: an event
// with no end has not finished happening and cannot be aged out by its start.
func Prune(ctx context.Context, db *gorm.DB, now time.Time) (int64, error) {
	cutoff := now.UTC().Add(-Retention)
	result := db.WithContext(ctx).
		Where("ended_at IS NOT NULL AND ended_at < ?", cutoff).
		Delete(&models.Event{})
	return result.RowsAffected, result.Error
}
