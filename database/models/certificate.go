package models

import "time"

// CertificateAlert records the last time a certificate tier was announced for one
// (task, node, tier). It exists because the alert is about a *countdown*, not about
// a state change: without a record the hourly check would send the same "5 days
// left" message twenty-four times a day, and an operator would turn the channel off.
//
// The key is the tier, not the exact remaining days: a certificate passing from 7
// to 6 days must not re-announce, and passing from 7 to 3 must.
type CertificateAlert struct {
	TaskID   uint   `json:"task_id" gorm:"primaryKey;autoIncrement:false"`
	Client   string `json:"client" gorm:"primaryKey;type:varchar(36);not null"`
	TierDays int    `json:"tier_days" gorm:"primaryKey;autoIncrement:false"`
	// LastNotified is when this tier was last sent. A reading that has been
	// announced is not re-announced until the cooldown passes; the row is left
	// behind so a restart does not replay it.
	LastNotified time.Time `json:"last_notified" gorm:"not null"`
}
