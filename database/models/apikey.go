package models

import "time"

// APIKey stores only a digest, never the token. Legacy archives/WAL may still
// contain the retired global credential and require normal secret retention.
type APIKey struct {
	ID          string     `json:"id" gorm:"type:varchar(36);primaryKey"`
	Name        string     `json:"name" gorm:"type:varchar(80);not null"`
	TokenDigest string     `json:"-" gorm:"type:varchar(64);not null;uniqueIndex"`
	Scopes      []string   `json:"scopes" gorm:"serializer:json;type:text;not null"`
	IssuedBy    string     `json:"issued_by" gorm:"type:varchar(36)"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at" gorm:"index"`
	RevokedAt   *time.Time `json:"revoked_at"`
	// AllowedCIDRs limits where this key may be used. Empty means any address —
	// which is what every key issued before this column existed means, so the
	// upgrade does not lock anybody out of a working credential.
	//
	// The column is pinned: gorm's default naming splits "CIDRs" into "C", "ID",
	// "Rs" and produces allowed_c_id_rs, which reads like a typo in every query.
	AllowedCIDRs []string `json:"allowed_cidrs" gorm:"column:allowed_cidrs;serializer:json;type:text"`
	// LastUsedAt is the last time this key authenticated a request, written at
	// most once per lastUsedWriteInterval so a busy scraper does not turn every
	// request into an UPDATE. It is a convenience for the operator, not an audit
	// trail: the audit log is the record.
	LastUsedAt *time.Time `json:"last_used_at"`
}
