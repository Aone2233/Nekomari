// Package configtest helps tests of code that reads a setting.
package configtest

import (
	"testing"

	"github.com/Aone2233/nekomari/internal/config"
)

// Without removes settings for the duration of a test and puts the old ones back after it.
func Without(t *testing.T, keys ...string) {
	t.Helper()
	db := config.Database()
	var previous []config.ConfigItem
	if err := db.Where("key IN ?", keys).Find(&previous).Error; err != nil {
		t.Fatal(err)
	}
	remove := func() {
		if err := db.Where("key IN ?", keys).Delete(&config.ConfigItem{}).Error; err != nil {
			t.Fatal(err)
		}
	}
	remove()
	t.Cleanup(func() {
		remove()
		if len(previous) > 0 {
			if err := db.Create(&previous).Error; err != nil {
				t.Error(err)
			}
		}
	})
}

// OnByDefault checks code that goes by a switch which the panel has on by default. Code that finds
// no such setting saves what it falls back to, so a wrong fallback turns the switch off for good.
// A setting that cannot be read must count as off and be left alone.
//
// act runs the code and returns whether it took the switch for on. readable tells it whether the
// code should have reported an error.
func OnByDefault(t *testing.T, key string, act func(t *testing.T, readable bool) bool) {
	t.Helper()
	const missing = ""
	for _, tc := range []struct {
		name, stored string
		readable     bool
		on           bool
		after        string
	}{
		{"missing", missing, true, true, "true"},
		{"on", "true", true, true, "true"},
		{"off", "false", true, false, "false"},
		{"on, cannot be read", "true", false, false, "true"},
		{"off, cannot be read", "false", false, false, "false"},
		{"missing, cannot be read", missing, false, false, missing},
	} {
		t.Run(tc.name, func(t *testing.T) {
			Without(t, key)
			db := config.Database()
			if tc.stored != missing {
				if err := db.Create(&config.ConfigItem{Key: key, Value: tc.stored}).Error; err != nil {
					t.Fatal(err)
				}
			}
			rename := func(from, to string) {
				if err := db.Exec("ALTER TABLE " + from + " RENAME TO " + to).Error; err != nil {
					t.Fatal(err)
				}
			}
			// A callback that fails the query would race with what other tests left running.
			hidden := false
			show := func() {
				if hidden {
					hidden = false
					rename("configs_hidden", "configs")
				}
			}
			t.Cleanup(show)
			if !tc.readable {
				rename("configs", "configs_hidden")
				hidden = true
			}
			on := act(t, tc.readable)
			show()

			if on != tc.on {
				t.Errorf("%s was taken for %v, want %v", key, on, tc.on)
			}
			var rows []config.ConfigItem
			if err := db.Where("key = ?", key).Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			after := missing
			if len(rows) > 0 {
				after = rows[0].Value
			}
			if after != tc.after {
				t.Errorf("%s is %q afterwards, want %q", key, after, tc.after)
			}
		})
	}
}
