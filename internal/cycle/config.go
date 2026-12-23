package cycle

import (
	"errors"
	"strings"
	"time"
)

// Config is how one node's billing period is defined, when the panel is the one defining it.
//
// Why this type exists at all: the agent has always owned the answer (--month-rotate, resolved at
// the host's local midnight) and reported a cumulative total without saying which window it covers.
// The panel then guessed -- one global traffic_month_rotate for the whole fleet, computed in the
// panel's own time.Local -- so a node whose agent resets on the 11th in CET was compared against a
// window starting on the 1st in the panel's zone. Measured on this deployment 2026-12-23: the node's
// cycle began 2026-12-10 23:00 UTC while the panel's forecast assumed 2026-12-01.
//
// Mode selects who defines the period, and the default is ModeAgent, which means "the panel does not
// invent one": a Config the panel cannot resolve is reported as ErrNoPanelCycle, and callers keep the
// old behaviour instead of silently computing a different window than the node is in.
type Config struct {
	Mode Mode `json:"mode"`
	// ResetDay is the day of the month the period starts, 1..31. A day the month does not have rolls
	// forward to the first of the next month, which is the agent's own rule.
	ResetDay int `json:"reset_day,omitempty"`
	// ResetTime is "HH:MM:SS" in Timezone; empty means 00:00:00.
	ResetTime string `json:"reset_time,omitempty"`
	// IntervalDays with Anchor is the fixed-length form: a period every IntervalDays starting at
	// Anchor.
	IntervalDays int        `json:"interval_days,omitempty"`
	Anchor       *time.Time `json:"anchor_at,omitempty"`
	// Timezone is an IANA name. Empty means the panel's local zone, which is only right when the node
	// is in it -- so a caller that cares should set it.
	Timezone string `json:"timezone,omitempty"`
}

// Mode is who defines a node's billing period.
type Mode string

const (
	// ModeAgent is the default: the node's own agent decides, and the panel has no opinion. It is not
	// "monthly with unknown settings" -- pretending it were is what produced the wrong window.
	ModeAgent Mode = "agent"
	// ModeMonthly is a day of the month, at a time, in a zone.
	ModeMonthly Mode = "monthly"
	// ModeFixedDays is a period of IntervalDays starting from Anchor, for providers that bill on a
	// length rather than a calendar day.
	ModeFixedDays Mode = "fixed_days"
	// ModeManual is an operator-declared period start, for a provider whose cycle began at a moment
	// nobody can express as a rule. It needs IntervalDays to have an end at all.
	ModeManual Mode = "manual"
)

// ErrNoPanelCycle means the panel has no basis to compute this node's period, so the caller must not
// substitute one. Returned for ModeAgent and for an unset mode.
var ErrNoPanelCycle = errors.New("the panel does not define this node's billing cycle")

// Normalize validates the config and fills the defaults that make it usable, returning a copy.
func (c Config) Normalize() (Config, error) {
	if c.Mode == "" {
		c.Mode = ModeAgent
	}
	if c.Timezone != "" {
		if _, err := time.LoadLocation(c.Timezone); err != nil {
			return c, errors.New("unknown timezone: " + c.Timezone)
		}
	}
	switch c.Mode {
	case ModeAgent:
		return c, nil
	case ModeMonthly:
		if c.ResetDay < 1 || c.ResetDay > 31 {
			return c, &InvalidResetDayError{ResetDay: c.ResetDay}
		}
		if _, err := parseResetTime(c.ResetTime); err != nil {
			return c, err
		}
	case ModeFixedDays:
		if c.IntervalDays < 1 {
			return c, errors.New("fixed_days needs interval_days of at least 1")
		}
		if c.Anchor == nil {
			return c, errors.New("fixed_days needs an anchor_at")
		}
	case ModeManual:
		if c.Anchor == nil {
			return c, errors.New("manual needs an anchor_at to mark where the period began")
		}
		if c.IntervalDays < 1 {
			return c, errors.New("manual needs interval_days to know where the period ends")
		}
	default:
		return c, errors.New("unknown cycle mode: " + string(c.Mode))
	}
	return c, nil
}

// BoundsFor returns the period containing reference for this config.
//
// ErrNoPanelCycle is returned for ModeAgent rather than a zero Cycle: a caller that received a
// plausible-looking window would publish a total for a period the node is not in, which is the defect
// this type was added to stop.
func BoundsFor(cfg Config, reference time.Time) (Cycle, error) {
	cfg, err := cfg.Normalize()
	if err != nil {
		return Cycle{}, err
	}
	if cfg.Mode == ModeAgent {
		return Cycle{}, ErrNoPanelCycle
	}
	location := time.Local
	if cfg.Timezone != "" {
		location, _ = time.LoadLocation(cfg.Timezone) // validated by Normalize
	}
	switch cfg.Mode {
	case ModeMonthly:
		offset, err := parseResetTime(cfg.ResetTime)
		if err != nil {
			return Cycle{}, err
		}
		// Shift into a clock whose midnight is the reset instant, so the tested rollover logic in
		// Bounds is reused rather than re-derived: reset at 08:00 on the 5th is midnight on the 5th
		// in (reference - 8h).
		window, err := Bounds(cfg.ResetDay, location, reference.Add(-offset))
		if err != nil {
			return Cycle{}, err
		}
		window.Start = window.Start.Add(offset)
		window.End = window.End.Add(offset)
		return window, nil
	case ModeFixedDays:
		length := time.Duration(cfg.IntervalDays) * 24 * time.Hour
		anchor := cfg.Anchor.UTC()
		if reference.Before(anchor) {
			return Cycle{}, errors.New("reference is before the cycle anchor")
		}
		elapsed := reference.Sub(anchor)
		start := anchor.Add((elapsed / length) * length)
		return Cycle{Start: start, End: start.Add(length), ResetDay: cfg.IntervalDays, Location: anchoredLocation(cfg)}, nil
	case ModeManual:
		length := time.Duration(cfg.IntervalDays) * 24 * time.Hour
		anchor := cfg.Anchor.UTC()
		if reference.Before(anchor) {
			return Cycle{}, errors.New("reference is before the cycle anchor")
		}
		if reference.Sub(anchor) >= length {
			// The operator declared one period and it has run out: reporting a window that ended
			// before the reference would let a caller treat stale usage as current.
			return Cycle{}, errors.New("the manual period has ended; declare the next one")
		}
		return Cycle{Start: anchor, End: anchor.Add(length), ResetDay: cfg.IntervalDays, Location: anchoredLocation(cfg)}, nil
	}
	return Cycle{}, errors.New("unknown cycle mode: " + string(cfg.Mode))
}

func anchoredLocation(cfg Config) string {
	if cfg.Timezone != "" {
		return cfg.Timezone
	}
	return time.Local.String()
}

// parseResetTime turns "HH:MM:SS" into an offset from local midnight.
func parseResetTime(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	parsed, err := time.Parse("15:04:05", value)
	if err != nil {
		return 0, errors.New("reset_time must be HH:MM:SS, got " + value)
	}
	return time.Duration(parsed.Hour())*time.Hour + time.Duration(parsed.Minute())*time.Minute + time.Duration(parsed.Second())*time.Second, nil
}
