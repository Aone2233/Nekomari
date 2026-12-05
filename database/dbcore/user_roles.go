package dbcore

import (
	"gorm.io/gorm"

	"github.com/Aone2233/nekomari/database/models"
)

// backfillUserRoles sets a role on every account written before roles existed.
//
// The column defaults to ”, and an empty role is read as admin everywhere, so
// the backfill is not what makes an upgrade safe — the read path is. It exists
// so that the stored value stops being ambiguous: after this runs, a row's role
// means what it says, and an admin looking at the table cannot mistake "written
// before roles existed" for "deliberately has no role".
//
// It must stay idempotent and must never widen or narrow an existing role: the
// WHERE clause only touches the empty value.
func backfillUserRoles(db *gorm.DB) error {
	return db.Model(&models.User{}).
		Where("role = ?", "").
		UpdateColumn("role", models.UserRoleAdmin).Error
}
