package dbcore

import (
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openRoleTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := t.TempDir() + "/roles.db"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Windows refuses to remove the database file while the driver still holds
	// it open, so the TempDir cleanup fails unless the pool is closed first.
	// Same shape as task_history_test.go.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

// The upgrade path in one test: a row written before roles existed carries the
// column default, reads as admin, and gets an explicit admin role written once.
func TestBackfillUserRolesPromotesLegacyRowsToAdmin(t *testing.T) {
	db := openRoleTestDB(t)
	legacy := models.User{UUID: "u-legacy", Username: "legacy", Passwd: "x", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatalf("create: %v", err)
	}

	// Before the backfill: the stored value is empty, and the read path must
	// already treat it as admin — that is what makes the upgrade safe even if
	// the backfill never ran.
	var stored models.User
	if err := db.Where("uuid = ?", "u-legacy").First(&stored).Error; err != nil {
		t.Fatalf("read: %v", err)
	}
	if stored.Role != "" {
		t.Fatalf("newly created legacy row has role %q, want the empty default", stored.Role)
	}
	if got := stored.EffectiveRole(); got != models.UserRoleAdmin {
		t.Fatalf("EffectiveRole() on an empty role = %q, want admin", got)
	}

	if err := backfillUserRoles(db); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if err := db.Where("uuid = ?", "u-legacy").First(&stored).Error; err != nil {
		t.Fatalf("read after backfill: %v", err)
	}
	if stored.Role != models.UserRoleAdmin {
		t.Fatalf("after backfill role = %q, want admin", stored.Role)
	}
}

// The backfill must never rewrite a deliberate role: running it on every start
// would otherwise silently promote every viewer back to admin.
func TestBackfillUserRolesLeavesExistingRolesAlone(t *testing.T) {
	db := openRoleTestDB(t)
	rows := []models.User{
		{UUID: "u-viewer", Username: "viewer", Passwd: "x", Role: models.UserRoleViewer},
		{UUID: "u-operator", Username: "operator", Passwd: "x", Role: models.UserRoleOperator},
		{UUID: "u-admin", Username: "admin", Passwd: "x", Role: models.UserRoleAdmin},
	}
	for _, row := range rows {
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("create %s: %v", row.UUID, err)
		}
	}
	if err := backfillUserRoles(db); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	for _, want := range rows {
		var got models.User
		if err := db.Where("uuid = ?", want.UUID).First(&got).Error; err != nil {
			t.Fatalf("read %s: %v", want.UUID, err)
		}
		if got.Role != want.Role {
			t.Errorf("%s role = %q after backfill, want %q", want.UUID, got.Role, want.Role)
		}
	}
}

// Idempotence: the backfill runs on every startup, so a second pass must be a
// no-op rather than flipping anything.
func TestBackfillUserRolesIsIdempotent(t *testing.T) {
	db := openRoleTestDB(t)
	if err := db.Create(&models.User{UUID: "u", Username: "u", Passwd: "x"}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := backfillUserRoles(db); err != nil {
			t.Fatalf("backfill pass %d: %v", i, err)
		}
	}
	var got models.User
	if err := db.Where("uuid = ?", "u").First(&got).Error; err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.Role != models.UserRoleAdmin {
		t.Fatalf("role = %q after three passes, want admin", got.Role)
	}
}

// The tri-state of a stored role, because a wrong answer in either direction is
// a privilege change: empty and unknown mean admin (what they could do before),
// and only the three known values are taken at face value.
func TestEffectiveRoleReadsLegacyAndUnknownAsAdmin(t *testing.T) {
	cases := map[string]string{
		"":                      models.UserRoleAdmin,
		models.UserRoleViewer:   models.UserRoleViewer,
		models.UserRoleOperator: models.UserRoleOperator,
		models.UserRoleAdmin:    models.UserRoleAdmin,
		"superuser":             models.UserRoleAdmin,
		"VIEWER":                models.UserRoleAdmin,
	}
	for stored, want := range cases {
		u := models.User{Role: stored}
		if got := u.EffectiveRole(); got != want {
			t.Errorf("EffectiveRole(%q) = %q, want %q", stored, got, want)
		}
	}
}
