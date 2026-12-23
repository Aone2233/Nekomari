package clients

import (
	"testing"

	"github.com/Aone2233/nekomari/database/models"
)

// admin:editClient takes a free map, so this is the second way into the six cycle columns. A mode the
// panel cannot resolve would make every later report of that node log a failure; a day of 0 would leave
// it accumulating nothing; a stray string would be stored and only discovered on the next report.
func TestCycleConfigFromUpdateValidatesTheMergedResult(t *testing.T) {
	stored := models.Client{UUID: "node-a", CycleMode: "agent"}
	cases := []struct {
		name    string
		current models.Client
		updates map[string]interface{}
		wantErr bool
	}{
		{
			name:    "a mode with no day is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "monthly"},
			wantErr: true,
		},
		{
			name:    "a partial update is validated against the stored day",
			current: models.Client{UUID: "node-a", CycleMode: "monthly", CycleResetDay: 11, CycleTimezone: "UTC"},
			updates: map[string]interface{}{"cycle_reset_time": "08:00:00"},
		},
		{
			name:    "a day that is not a whole number is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "monthly", "cycle_reset_day": 11.5},
			wantErr: true,
		},
		{
			name:    "a day that is a string is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "monthly", "cycle_reset_day": "eleven"},
			wantErr: true,
		},
		{
			name:    "an unknown timezone is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "monthly", "cycle_reset_day": 5, "cycle_timezone": "Mars/Olympus"},
			wantErr: true,
		},
		{
			name:    "a reset time that is not a time is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "monthly", "cycle_reset_day": 5, "cycle_reset_time": "8am"},
			wantErr: true,
		},
		{
			name:    "fixed_days without an anchor is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "fixed_days", "cycle_interval_days": 30},
			wantErr: true,
		},
		{
			name:    "an anchor that is not RFC3339 is refused",
			current: stored,
			updates: map[string]interface{}{"cycle_mode": "fixed_days", "cycle_interval_days": 30, "cycle_anchor_at": "2026-12-12"},
			wantErr: true,
		},
		{
			name:    "switching back to agent ignores the leftover fields",
			current: models.Client{UUID: "node-a", CycleMode: "monthly", CycleResetDay: 11, CycleTimezone: "UTC"},
			updates: map[string]interface{}{"cycle_mode": "agent"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := cycleConfigFromUpdate(tc.current, tc.updates)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("accepted an unusable cycle: %+v", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// The overlay must keep what the update does not mention: a form that submits only the fields the
// operator touched would otherwise erase the rest of the period.
func TestCycleConfigFromUpdateKeepsUnmentionedFields(t *testing.T) {
	current := models.Client{
		UUID: "node-a", CycleMode: "monthly", CycleResetDay: 11,
		CycleResetTime: "08:00:00", CycleTimezone: "Europe/Berlin",
	}
	cfg, err := cycleConfigFromUpdate(current, map[string]interface{}{"cycle_reset_day": float64(5)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ResetDay != 5 || cfg.ResetTime != "08:00:00" || cfg.Timezone != "Europe/Berlin" || cfg.Mode != "monthly" {
		t.Fatalf("merged config = %+v, want day 5 with the rest kept", cfg)
	}
}
