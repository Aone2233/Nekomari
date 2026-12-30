package accounts

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CheckPassword 检查密码是否正确
//
// 密码正确返回用户 UUID 和 true；密码错误返回空字符串和 false。
// KDF 并发槽位排队超时返回 ErrPasswordBusy，调用方必须把它当作「稍后重试」，
// 不能当作密码错误 —— 否则并发登录时所有人（含管理员）都会看到「密码错误」。
func CheckPassword(username, passwd string) (uuid string, success bool, err error) {
	db := dbcore.GetDBInstance()
	var user models.User
	result := db.Where("username = ?", username).First(&user)
	if result.Error != nil {
		// 静默处理错误，不显示日志
		return "", false, nil
	}
	ok, legacy, err := verifyPassword(user.Passwd, passwd)
	if err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}
	if legacy {
		// Best effort: a saturated KDF must not fail an otherwise valid login.
		if hashed, hashErr := hashPassword(passwd); hashErr == nil {
			// Compare-and-swap cannot overwrite a concurrent password reset.
			result := db.Model(&models.User{}).Where("uuid = ? AND passwd = ?", user.UUID, user.Passwd).Update("passwd", hashed)
			if result.Error == nil && result.RowsAffected == 0 {
				return "", false, nil
			}
		}
	}
	return user.UUID, true, nil
}

// ForceResetPassword 强制重置用户密码
func ForceResetPassword(username, passwd string) (err error) {
	db := dbcore.GetDBInstance()
	hashed, err := hashPassword(passwd)
	if err != nil {
		return err
	}
	result := db.Model(&models.User{}).Where("username = ?", username).Update("passwd", hashed)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("无法找到用户名")
	}
	return DeleteAllSessions()
}

func CreateAccount(username, passwd string) (user models.User, err error) {
	return CreateAccountWithDB(dbcore.GetDBInstance(), username, passwd)
}

// CreateAccountWithDB inserts an account without applying NormalizeUsername or the
// password minimum, and that is deliberate rather than an oversight.
//
// Its only caller is the first-run installer, which enforces a stronger policy
// before reaching here — 8-256 characters, mixed case and a digit, verified
// through `POST /api/install/complete`. Adding the RPC-facing 3/6 rule inside this
// function would make the installer's guard look like the weaker one and invite
// someone to delete it. If a second caller appears, it needs its own guard.
func CreateAccountWithDB(db *gorm.DB, username, passwd string) (user models.User, err error) {
	hashedPassword, err := hashPassword(passwd)
	if err != nil {
		return models.User{}, err
	}
	user = models.User{
		UUID:     uuid.New().String(),
		Username: username,
		Passwd:   hashedPassword,
	}
	err = db.Create(&user).Error
	if err != nil {
		return models.User{}, err
	}
	return user, nil
}

func DeleteAccountByUsername(username string) (err error) {
	return DeleteAccountByUsernameWithDB(dbcore.GetDBInstance(), username)
}

func DeleteAccountByUsernameWithDB(db *gorm.DB, username string) (err error) {
	err = db.Where("username = ?", username).Delete(&models.User{}).Error
	if err != nil {
		return err
	}
	return nil
}

func GetUserByUUID(uuid string) (user models.User, err error) {
	db := dbcore.GetDBInstance()
	err = db.Where("uuid = ?", uuid).First(&user).Error
	if err != nil {
		return models.User{}, err
	}
	return user, nil
}

// 通过 SSO 信息获取用户
func GetUserBySSO(ssoID string) (user models.User, err error) {
	db := dbcore.GetDBInstance()

	// 首先尝试查找已存在的用户
	err = db.Where("sso_id = ?", ssoID).First(&user).Error
	if err == nil {
		return user, nil
	}

	// 如果找不到用户，返回明确的错误信息
	return models.User{}, fmt.Errorf("用户不存在：%s", ssoID)
}

func BindingExternalAccount(uuid string, sso_id string) error {
	db := dbcore.GetDBInstance()
	err := db.Model(&models.User{}).Where("uuid = ?", uuid).Update("sso_id", sso_id).Error
	if err != nil {
		return err
	}
	return nil
}

func UnbindExternalAccount(uuid string) error {
	db := dbcore.GetDBInstance()
	err := db.Model(&models.User{}).Where("uuid = ?", uuid).Update("sso_id", "").Error
	if err != nil {
		return err
	}
	return nil
}

func UpdateUser(uuid string, name, password, sso_type *string) error {
	db := dbcore.GetDBInstance()
	// Check if user exists
	var existingUser models.User
	result := db.Where("uuid = ?", uuid).First(&existingUser)
	if result.Error != nil {
		return fmt.Errorf("user not found: %s", uuid)
	}
	updates := make(map[string]interface{})
	if name != nil {
		// The REST handler's `len(*req.Name) < 3` counts bytes, so a two-character
		// CJK name (6 bytes) passed it, and the data layer checked nothing at all.
		// One rule, in one place, in characters.
		normalized, err := NormalizeUsername(*name)
		if err != nil {
			return err
		}
		updates["username"] = normalized
	}
	if password != nil {
		if utf8.RuneCountInString(*password) < MinPasswordLength {
			return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
		}
		hashed, err := hashPassword(*password)
		if err != nil {
			return err
		}
		updates["passwd"] = hashed
	}
	if sso_type != nil {
		updates["sso_type"] = *sso_type
	}
	updates["updated_at"] = time.Now().UTC()
	err := db.Model(&models.User{}).Where("uuid = ?", uuid).Updates(updates).Error
	if err != nil {
		return err
	}
	if password != nil {
		DeleteAllSessions()
	}
	return nil
}

// ErrLastAdmin is returned when an operation would leave the panel with no
// account able to administer it.
var ErrLastAdmin = errors.New("refusing to remove the last admin; promote another account first")

// ListUsers returns every account, without password or 2FA material.
//
// Deliberately not a `models.User` slice: that struct carries `Passwd` and
// `TwoFactor`, and a caller that serialises it would ship both. This is the only
// projection the account-management UI needs.
type UserSummary struct {
	UUID      string    `json:"uuid"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	SSOType   string    `json:"sso_type"`
	CreatedAt time.Time `json:"created_at"`
}

func ListUsers() ([]UserSummary, error) {
	db := dbcore.GetDBInstance()
	var users []models.User
	if err := db.Order("created_at asc").Find(&users).Error; err != nil {
		return nil, err
	}
	out := make([]UserSummary, 0, len(users))
	for _, u := range users {
		out = append(out, UserSummary{
			UUID: u.UUID, Username: u.Username, Role: u.EffectiveRole(),
			SSOType: u.SSOType, CreatedAt: u.CreatedAt,
		})
	}
	return out, nil
}

// CreateAccountWithRole creates a second account at an explicit tier.
func CreateAccountWithRole(username, passwd, role string) (models.User, error) {
	username, err := NormalizeUsername(username)
	if err != nil {
		return models.User{}, err
	}
	if err := ValidateRole(role); err != nil {
		return models.User{}, err
	}
	if utf8.RuneCountInString(passwd) < MinPasswordLength {
		return models.User{}, fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	hashed, hashErr := hashPassword(passwd)
	if hashErr != nil {
		return models.User{}, hashErr
	}
	db := dbcore.GetDBInstance()
	var count int64
	if err := db.Model(&models.User{}).Count(&count).Error; err != nil {
		return models.User{}, err
	}
	if count >= MaxAccounts {
		return models.User{}, fmt.Errorf("this panel already holds %d accounts, the maximum", MaxAccounts)
	}
	user := models.User{
		UUID:     uuid.New().String(),
		Username: username,
		Passwd:   hashed,
		Role:     role,
	}
	if err := db.Create(&user).Error; err != nil {
		return models.User{}, err
	}
	return user, nil
}

// SetUserRole changes one account's tier and returns the previous value.
//
// The "keep at least one admin" decision is made inside this transaction, not by
// the caller: guarding it separately is a read-then-write race, and two admins
// demoting each other at the same moment would both read the old count and leave
// the panel with none. SQLite serialises writers anyway, but MySQL and
// PostgreSQL do not, and the invariant is not allowed to depend on the driver.
func SetUserRole(uuid, role string) (previous string, err error) {
	if err := ValidateRole(role); err != nil {
		return "", err
	}
	db := dbcore.GetDBInstance()
	err = db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Where("uuid = ?", uuid).First(&user).Error; err != nil {
			return err
		}
		previous = user.EffectiveRole()

		if role != models.UserRoleAdmin && previous == models.UserRoleAdmin {
			var admins int64
			if err := tx.Model(&models.User{}).
				Where("role = ? OR role = ? OR role IS NULL", models.UserRoleAdmin, "").
				Count(&admins).Error; err != nil {
				return err
			}
			if admins <= 1 {
				return ErrLastAdmin
			}
		}
		return tx.Model(&models.User{}).Where("uuid = ?", uuid).Update("role", role).Error
	})
	if err != nil {
		return "", err
	}
	// A demotion must not leave a live session holding the old tier: the role is
	// read per request, but a stale cookie would still be an admin cookie until
	// it expired. Dropping the sessions turns "changed their role" into "sign in
	// again", which is the only honest result of a privilege change.
	if levelOfRole(previous) > levelOfRole(role) {
		if err := db.Where("uuid = ?", uuid).Delete(&models.Session{}).Error; err != nil {
			return previous, err
		}
		forgetAllSessions()
	}
	return previous, nil
}

// DeleteAccountByUUID removes one account and its sessions.
//
// The last-admin check is in the same transaction as the delete, for the same
// reason SetUserRole keeps its own: a separate check is a race.
func DeleteAccountByUUID(uuid string) error {
	db := dbcore.GetDBInstance()
	if err := db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Where("uuid = ?", uuid).First(&user).Error; err != nil {
			return err
		}
		if user.EffectiveRole() == models.UserRoleAdmin {
			var admins int64
			if err := tx.Model(&models.User{}).
				Where("role = ? OR role = ? OR role IS NULL", models.UserRoleAdmin, "").
				Count(&admins).Error; err != nil {
				return err
			}
			if admins <= 1 {
				return ErrLastAdmin
			}
		}
		if err := tx.Where("uuid = ?", uuid).Delete(&models.User{}).Error; err != nil {
			return err
		}
		return tx.Where("uuid = ?", uuid).Delete(&models.Session{}).Error
	}); err != nil {
		return err
	}
	// The statements above invalidated the cache before the commit. The database's
	// single connection keeps a lookup from reading the account in between, but this
	// must not depend on the pool size.
	forgetAllSessions()
	return nil
}

// CountAdmins counts accounts that can still manage the panel.
func CountAdmins() (int64, error) {
	var n int64
	err := dbcore.GetDBInstance().Model(&models.User{}).
		Where("role = ? OR role = ? OR role IS NULL", models.UserRoleAdmin, "").
		Count(&n).Error
	return n, err
}

// MaxUsernameLength is the column width. SQLite does not enforce `varchar(50)`,
// so without this an 5000-character name is stored happily and only breaks on a
// driver that does enforce it — or in the UI, when the name is rendered.
const MaxUsernameLength = 50

// MinUsernameLength and MinPasswordLength match the rule the password-change path
// already enforced (`web/api/admin/update.go`: "at least 3 characters",
// "at least 6 characters"). Account creation had neither, so `admin:createUser`
// could mint an account with a one-character password that the panel's own edit
// form would refuse to set.
const (
	MinUsernameLength = 3
	MinPasswordLength = 6
)

// MaxAccounts bounds how many accounts one panel will hold.
//
// Nothing bounded this before: `admin:createUser` could be called in a loop and
// `ListUsers` returns every row without paging, so the account list grew without
// limit in both the database and the response. The rest of the panel bounds its
// inputs (see `web/rpc/jsonrpc/budget.go`), and an account is not a resource that
// a monitoring panel needs hundreds of. 100 is deliberately far above any real
// use — this is a runaway guard, not a licence tier.
const MaxAccounts = 100

// NormalizeUsername trims and validates an account name before it is stored.
//
// The RPC layer refuses an empty string, but that is not the same check: "   "
// and "line\nbreak" both passed it, and a newline in a username ends up in the
// audit log, the session list and any CSV export verbatim. Refused rather than
// silently coerced, because quietly turning " admin" into "admin" would let a
// second account collide with the first and the operator would never be told.
func NormalizeUsername(username string) (string, error) {
	trimmed := strings.TrimSpace(username)
	if trimmed == "" {
		return "", errors.New("username must not be empty")
	}
	if trimmed != username {
		return "", errors.New("username must not start or end with whitespace")
	}
	if n := utf8.RuneCountInString(trimmed); n < MinUsernameLength {
		return "", fmt.Errorf("username must be at least %d characters", MinUsernameLength)
	} else if n > MaxUsernameLength {
		return "", fmt.Errorf("username must be at most %d characters", MaxUsernameLength)
	}
	if strings.ContainsAny(trimmed, "\n\r\t") {
		return "", errors.New("username must not contain newlines or tabs")
	}
	return trimmed, nil
}

// ValidateRole rejects anything that is not one of the three tiers. Refused
// rather than coerced: silently storing a typo as admin would hand out the
// panel, and storing it as viewer would lock the operator out of their own edit.
func ValidateRole(role string) error {
	switch role {
	case models.UserRoleAdmin, models.UserRoleOperator, models.UserRoleViewer:
		return nil
	default:
		return fmt.Errorf("unknown role %q", role)
	}
}

func levelOfRole(role string) int {
	switch role {
	case models.UserRoleAdmin:
		return 3
	case models.UserRoleOperator:
		return 2
	case models.UserRoleViewer:
		return 1
	default:
		return 3
	}
}
