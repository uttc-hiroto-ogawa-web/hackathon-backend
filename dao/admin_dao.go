package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrLastOperator は、変更後に管理運用者が1人もいなくなる(運用できなくなる)ことを表す。
var ErrLastOperator = errors.New("dao: at least one operator is required")

// AdminEntry は管理者の一覧の1行。
type AdminEntry struct {
	UserID    uint      `json:"user_id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// RoleChange は権限の変更。Role が空なら権限の剥奪(一般ユーザーに戻す)。
type RoleChange struct {
	UserID uint
	Role   string
}

// AdminDAO は管理者権限の保存。
type AdminDAO interface {
	// GetRole はユーザーの管理者権限。無ければ空文字。
	GetRole(userID uint) (string, error)
	List() ([]AdminEntry, error)
	// ApplyRoleChanges は権限の変更をまとめて、全部成功するか全部取り消すかで反映する。
	// 反映後に管理運用者が0人になる場合は ErrLastOperator(何も変更しない)。
	ApplyRoleChanges(changes []RoleChange, grantedBy uint) error
	// NotifyEmails は、異常検知の通知を送る管理者のメールアドレス(退会・停止中のアカウントは除く)。
	NotifyEmails() ([]string, error)
	// CountOperators は管理運用者の人数。
	CountOperators() (int64, error)
	// BootstrapOperators は、管理運用者が1人もいないときだけ、指定のメールアドレスのユーザーを管理運用者にする(初期設定用)。
	BootstrapOperators(emails []string) (int, error)
}

type adminDAO struct{ db *gorm.DB }

func NewAdminDAO(db *gorm.DB) AdminDAO { return &adminDAO{db: db} }

func (d *adminDAO) GetRole(userID uint) (string, error) {
	var row model.AdminRole
	err := d.db.Where("user_id = ?", userID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return row.Role, nil
}

func (d *adminDAO) List() ([]AdminEntry, error) {
	var rows []AdminEntry
	err := d.db.Raw(`
		SELECT r.user_id AS user_id, u.username AS username, u.email AS email, r.role AS role, r.created_at AS created_at
		FROM admin_roles r JOIN users u ON u.id = r.user_id
		ORDER BY r.role ASC, r.created_at ASC`).Scan(&rows).Error
	return rows, err
}

func (d *adminDAO) CountOperators() (int64, error) {
	var n int64
	err := d.db.Model(&model.AdminRole{}).Where("role = ?", model.RoleOperator).Count(&n).Error
	return n, err
}

func (d *adminDAO) ApplyRoleChanges(changes []RoleChange, grantedBy uint) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		for _, ch := range changes {
			if ch.Role == "" {
				if err := tx.Where("user_id = ?", ch.UserID).Delete(&model.AdminRole{}).Error; err != nil {
					return err
				}
				continue
			}
			by := grantedBy
			row := model.AdminRole{UserID: ch.UserID, Role: ch.Role, GrantedBy: &by}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "user_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"role", "granted_by", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return err
			}
		}
		// 反映後の管理運用者の人数を、行をロックして数える(同時に別の変更が入っても0人にならないように)
		var operators []model.AdminRole
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("role = ?", model.RoleOperator).Find(&operators).Error; err != nil {
			return err
		}
		if len(operators) == 0 {
			return ErrLastOperator
		}
		return nil
	})
}

func (d *adminDAO) NotifyEmails() ([]string, error) {
	var emails []string
	err := d.db.Raw(`
		SELECT DISTINCT u.email
		FROM admin_roles r JOIN users u ON u.id = r.user_id
		WHERE u.deleted_at IS NULL AND u.status = ? AND u.email <> ''`, model.UserStatusActive).Scan(&emails).Error
	return emails, err
}

func (d *adminDAO) BootstrapOperators(emails []string) (int, error) {
	n, err := d.CountOperators()
	if err != nil || n > 0 || len(emails) == 0 {
		return 0, err
	}
	var users []model.User
	if err := d.db.Where("email IN ? AND deleted_at IS NULL", emails).Find(&users).Error; err != nil {
		return 0, err
	}
	for _, u := range users {
		row := model.AdminRole{UserID: u.ID, Role: model.RoleOperator}
		if err := d.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return 0, err
		}
	}
	return len(users), nil
}
