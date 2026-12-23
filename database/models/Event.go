package models

import "time"

// Event is one thing that happened to one node, with a start and an end.
//
// Why rows instead of the counters that already exist: `system.restarts` answers "how many" but
// never "when", and it is inferred from a boot-identity or uptime change that lives in the panel's
// in-memory report batch, so a panel restart forgets what it was comparing against and the next
// reboot is lost. A row survives both. The same table answers "when was this node last
// unreachable" without re-deriving it from ping buckets.
//
// EndedAt is set even for an instant event (start == end) rather than left NULL: one predicate
// then means "this interval is still open", instead of one convention per kind. Detail is a JSON
// object whose shape depends on Kind, stored as text because the fields differ per kind and
// nothing queries inside it -- see internal/eventlog for the shapes that exist today.
type Event struct {
	ID         uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	ClientUUID string     `json:"client_uuid" gorm:"type:varchar(36);not null;index:idx_event_client_start,priority:1;index:idx_event_kind_start,priority:2"`
	Kind       string     `json:"kind" gorm:"type:varchar(32);not null;index:idx_event_kind_start,priority:1"`
	StartedAt  time.Time  `json:"started_at" gorm:"not null;index:idx_event_client_start,priority:2"`
	EndedAt    *time.Time `json:"ended_at,omitempty" gorm:"index"`
	Detail     string     `json:"detail,omitempty" gorm:"type:longtext"`
	CreatedAt  time.Time  `json:"-"`
}
