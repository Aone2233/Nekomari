package accounts

import (
	"fmt"
	"time"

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
		updates["username"] = *name
	}
	if password != nil {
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
	if err := ValidateRole(role); err != nil {
		return models.User{}, err
	}
	hashed, err := hashPassword(passwd)
	if err != nil {
		return models.User{}, err
	}
	user := models.User{
		UUID:     uuid.New().String(),
		Username: username,
		Passwd:   hashed,
		Role:     role,
	}
	if err := dbcore.GetDBInstance().Create(&user).Error; err != nil {
		return models.User{}, err
	}
	return user, nil
}

// SetUserRole changes one account's tier and returns the previous value.
func SetUserRole(uuid, role string) (previous string, err error) {
	if err := ValidateRole(role); err != nil {
		return "", err
	}
	db := dbcore.GetDBInstance()
	user, err := GetUserByUUID(uuid)
	if err != nil {
		return "", err
	}
	previous = user.EffectiveRole()
	if err := db.Model(&models.User{}).Where("uuid = ?", uuid).Update("role", role).Error; err != nil {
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
func DeleteAccountByUUID(uuid string) error {
	db := dbcore.GetDBInstance()
	if err := db.Where("uuid = ?", uuid).Delete(&models.User{}).Error; err != nil {
		return err
	}
	return db.Where("uuid = ?", uuid).Delete(&models.Session{}).Error
}

// CountAdmins counts accounts that can still manage the panel.
func CountAdmins() (int64, error) {
	var n int64
	err := dbcore.GetDBInstance().Model(&models.User{}).
		Where("role = ? OR role = ? OR role IS NULL", models.UserRoleAdmin, "").
		Count(&n).Error
	return n, err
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
