package accounts

import (
	"fmt"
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

	accepted := []string{"admin", "abc", "user-1", "用户名", strings.Repeat("x", 50)}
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
	// Two characters is under the minimum, three CJK characters is not.
	if _, err := NormalizeUsername("两字"); err == nil {
		t.Fatal("a 2-character CJK name was accepted below the minimum")
	}
	if _, err := NormalizeUsername("三个字"); err != nil {
		t.Fatalf("a 3-character CJK name was refused: %v", err)
	}
}

// CreateAccountWithRole must apply the same rule, or the check is only advisory.
func TestCreateAccountWithRoleRefusesBadNames(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()
	for _, name := range []string{"", "  ", "a\nb", strings.Repeat("y", 51), "ab"} {
		if u, err := CreateAccountWithRole(name, "password", models.UserRoleViewer); err == nil {
			_ = DeleteAccountByUUID(u.UUID)
			t.Errorf("CreateAccountWithRole(%q) created an account", name)
		}
	}
	// And a good one still works, so the test is not passing because everything fails.
	u, err := CreateAccountWithRole("username-ok", "password", models.UserRoleViewer)
	if err != nil {
		t.Fatalf("a valid name was refused: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteAccountByUUID(u.UUID)
		db.Where("uuid = ?", u.UUID).Delete(&models.User{})
	})
}

// Account creation must enforce the same minimums the password-change path
// already did. Before this, `admin:createUser` could mint an account with a
// one-character password that the panel's own edit form refused to set — the two
// doors disagreed about what a credential is.
func TestCreationMatchesTheChangePathMinimums(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	if u, err := CreateAccountWithRole("shortpw", "short", models.UserRoleViewer); err == nil {
		_ = DeleteAccountByUUID(u.UUID)
		t.Fatal("a 5-character password was accepted; the change path requires 6")
	} else if !strings.Contains(err.Error(), "at least") {
		t.Fatalf("refusal did not say why: %v", err)
	}

	u, err := CreateAccountWithRole("exactly6", "123456", models.UserRoleViewer)
	if err != nil {
		t.Fatalf("a 6-character password was refused: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteAccountByUUID(u.UUID)
		db.Where("uuid = ?", u.UUID).Delete(&models.User{})
	})
}

// The rename path had its own check in the REST handler and none in the data
// layer. That handler used `len()`, which counts bytes: a two-character CJK name
// is six bytes and passed a rule that said "at least 3 characters".
func TestUpdateUserRefusesWhatCreationRefuses(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	u, err := CreateAccountWithRole("renametest", "password", models.UserRoleViewer)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteAccountByUUID(u.UUID)
		db.Where("uuid = ?", u.UUID).Delete(&models.User{})
	})

	two := "两字"
	if len(two) < MinUsernameLength {
		t.Fatalf("%q is %d bytes, so this test does not exercise the byte/character gap", two, len(two))
	}
	if err := UpdateUser(u.UUID, &two, nil, nil); err == nil {
		t.Fatal("a 2-character CJK name was accepted by the rename path")
	}

	three := "三个字"
	if err := UpdateUser(u.UUID, &three, nil, nil); err != nil {
		t.Fatalf("a 3-character CJK name was refused: %v", err)
	}

	short := "abc"
	if err := UpdateUser(u.UUID, nil, &short, nil); err == nil {
		t.Fatal("a 3-character password was accepted by the rename path")
	}
	long := "longenough"
	if err := UpdateUser(u.UUID, nil, &long, nil); err != nil {
		t.Fatalf("a valid password was refused: %v", err)
	}
}

// Nothing bounded the account count: the create RPC could be called in a loop and
// `ListUsers` returns every row without paging, so both the table and the response
// grew without limit. The rest of the panel bounds its inputs (`budget.go`).
func TestAccountCountIsBounded(t *testing.T) {
	restoreSessionCaches(t)
	db := dbcore.GetDBInstance()

	// Fill to one below the limit, then prove the last two behave.
	existing := int64(0)
	if err := db.Model(&models.User{}).Count(&existing).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	created := make([]string, 0, MaxAccounts)
	t.Cleanup(func() {
		for _, uuid := range created {
			db.Where("uuid = ?", uuid).Delete(&models.User{})
		}
	})
	for int64(len(created))+existing < MaxAccounts-1 {
		name := fmt.Sprintf("filler%03d", len(created))
		u, err := CreateAccountWithRole(name, "password", models.UserRoleViewer)
		if err != nil {
			t.Fatalf("fill at %d: %v", len(created), err)
		}
		created = append(created, u.UUID)
	}

	// The one that reaches the limit is allowed.
	last, err := CreateAccountWithRole("lastslot", "password", models.UserRoleViewer)
	if err != nil {
		t.Fatalf("the account that reaches the limit was refused: %v", err)
	}
	created = append(created, last.UUID)

	// The next one is not.
	if u, err := CreateAccountWithRole("overflow", "password", models.UserRoleViewer); err == nil {
		db.Where("uuid = ?", u.UUID).Delete(&models.User{})
		t.Fatalf("the %dth account was accepted past the limit", MaxAccounts+1)
	}
}
