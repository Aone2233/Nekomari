package accounts

import (
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
)

// An account name reaches the session list, the audit log and any CSV export
// verbatim, and SQLite does not enforce the column's `varchar(50)`. These pin the
// boundary the data layer now holds, which the RPC layer's non-empty check did
// not: it accepted "   ", a newline, and 5000 characters.
func TestNormalizeUsername(t *testing.T) {
	refused := map[string]string{
		"":                      "empty",
		"   ":                   "whitespace only",
		" admin":                "leading space",
		"admin ":                "trailing space",
		"line\nbreak":           "newline",
		"tab\there":             "tab",
		strings.Repeat("x", 51): "one over the column width",
	}
	for input, why := range refused {
		if _, err := NormalizeUsername(input); err == nil {
			t.Errorf("NormalizeUsername(%q) was accepted (%s)", input, why)
		}
	}

	accepted := []string{"admin", "v", "user-1", "用户", strings.Repeat("x", 50)}
	for _, input := range accepted {
		got, err := NormalizeUsername(input)
		if err != nil {
			t.Errorf("NormalizeUsername(%q) refused: %v", input, err)
			continue
		}
		if got != input {
			t.Errorf("NormalizeUsername(%q) = %q, want it unchanged", input, got)
		}
	}
}

// The limit counts characters, not bytes: a 50-character CJK name is 150 bytes
// and must be accepted, or the rule would reject names it just told the operator
// were within 50.
func TestNormalizeUsernameCountsCharacters(t *testing.T) {
	fifty := strings.Repeat("用", 50)
	if len(fifty) <= MaxUsernameLength {
		t.Fatalf("this test is meaningless if %d bytes is not over %d", len(fifty), MaxUsernameLength)
	}
	if _, err := NormalizeUsername(fifty); err != nil {
		t.Fatalf("a 50-character CJK name was refused: %v", err)
	}
	if _, err := NormalizeUsername(strings.Repeat("用", 51)); err == nil {
		t.Fatal("a 51-character CJK name was accepted")
	}
}

// CreateAccountWithRole must apply the same rule, or the check is only advisory.
func TestCreateAccountWithRoleRefusesBadNames(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()
	for _, name := range []string{"", "  ", "a\nb", strings.Repeat("y", 51)} {
		if u, err := CreateAccountWithRole(name, "pw", models.UserRoleViewer); err == nil {
			_ = DeleteAccountByUUID(u.UUID)
			t.Errorf("CreateAccountWithRole(%q) created an account", name)
		}
	}
	// And a good one still works, so the test is not passing because everything fails.
	u, err := CreateAccountWithRole("username-ok", "pw", models.UserRoleViewer)
	if err != nil {
		t.Fatalf("a valid name was refused: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteAccountByUUID(u.UUID)
		db.Where("uuid = ?", u.UUID).Delete(&models.User{})
	})
}
