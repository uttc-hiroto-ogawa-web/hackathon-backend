package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/secure"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrLastOperator は、変更後に管理運用者が1人もいなくなる(運用できなくなる)ことを表す。
var ErrLastOperator = errors.New("dao: at least one operator is required")

// AdminEntry は管理者の一覧の1行。
type AdminEntry struct {
	UserID    uint        `json:"user_id"`
	Username  secure.Text `json:"username"`
	Email     secure.Text `json:"email"`
	Role      string      `json:"role"`
	CreatedAt time.Time   `json:"created_at"`
}

// RoleChange は権限の変更。Role が空なら権限の剥奪(一般ユーザーに戻す)。
type RoleChange struct {
	UserID uint
	Role   string
	// CancelListings は、一般のユーザーが管理者になる変更で true。そのユーザーの未売却の出品を、すべて取り消す。
	CancelListings bool
}

// AdminDAO は管理者権限の保存。
type AdminDAO interface {
	// GetRole はユーザーの管理者権限。無ければ空文字。
	GetRole(userID uint) (string, error)
	List() ([]AdminEntry, error)
	// ApplyRoleChanges は権限の変更をまとめて、全部成功するか全部取り消すかで反映する。
	// 反映後に管理運用者が0人になる場合は ErrLastOperator(何も変更しない)。
	// 管理者になっていなかったユーザーを管理者にする変更(CancelListings=true)では、そのユーザーの未売却の出品を、
	// 同じトランザクションで全て取り消す(削除する)。取り消した出品の数を返す。
	ApplyRoleChanges(changes []RoleChange, grantedBy uint) (cancelled int64, err error)
	// NotifyEmails は、異常検知の通知を送る管理者のメールアドレス(退会・停止中のアカウントは除く)。
	NotifyEmails() ([]string, error)
	// CountOperators は管理運用者の人数。
	CountOperators() (int64, error)
	// BootstrapOperators は、管理運用者が1人もいないときだけ、指定のメールアドレスのユーザーを管理運用者にする(初期設定用)。
	BootstrapOperators(emails []string) (int, error)
	// CancelListingsOfAdmins は、すでに管理者(管理運用者・管理閲覧者)になっているユーザー全員の、未売却の出品を取り消す。
	// 管理者は出品できないため、この制限を設ける前から管理者だったアカウントに残っている出品の整理用(何度実行しても同じ)。
	CancelListingsOfAdmins() (int64, error)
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

func (d *adminDAO) ApplyRoleChanges(changes []RoleChange, grantedBy uint) (int64, error) {
	var cancelled int64
	err := d.db.Transaction(func(tx *gorm.DB) error {
		cancelled = 0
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
			if ch.CancelListings {
				n, err := cancelUnsoldListings(tx, ch.UserID)
				if err != nil {
					return err
				}
				cancelled += n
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
	if err != nil {
		return 0, err
	}
	return cancelled, nil
}

// cancelUnsoldListings は、ユーザーの未売却の出品を、すべて取り消す(削除する)。
// 売却済みの商品は、購入者の購入履歴が残るよう、そのまま残す(通常の「出品の取り消し」と同じ扱い)。
// 取り消した商品へのいいね・閲覧の記録などは、外部キー(ON DELETE CASCADE)で一緒に消える。
func cancelUnsoldListings(tx *gorm.DB, sellerID uint) (int64, error) {
	res := tx.Where("seller_id = ? AND status <> ?", sellerID, model.StatusSold).Delete(&model.Product{})
	return res.RowsAffected, res.Error
}

func (d *adminDAO) CancelListingsOfAdmins() (int64, error) {
	res := d.db.Where("seller_id IN (SELECT user_id FROM admin_roles) AND status <> ?", model.StatusSold).Delete(&model.Product{})
	return res.RowsAffected, res.Error
}

func (d *adminDAO) NotifyEmails() ([]string, error) {
	// メールアドレスは暗号化して保存しているので、1行ずつ復号して受け取る(暗号文は毎回違うので DISTINCT は使えない)
	rows, err := d.db.Raw(`
		SELECT u.email
		FROM admin_roles r JOIN users u ON u.id = r.user_id
		WHERE u.deleted_at IS NULL AND u.status = ? AND u.email <> ''`, model.UserStatusActive).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var emails []string
	for rows.Next() {
		var e secure.Text
		if err := rows.Scan(&e); err != nil {
			return nil, err
		}
		if s := string(e); s != "" && !seen[s] {
			seen[s] = true
			emails = append(emails, s)
		}
	}
	return emails, rows.Err()
}

func (d *adminDAO) BootstrapOperators(emails []string) (int, error) {
	n, err := d.CountOperators()
	if err != nil || n > 0 || len(emails) == 0 {
		return 0, err
	}
	hashes := make([]string, 0, len(emails))
	for _, e := range emails {
		h, err := secure.BlindIndex(secure.PurposeEmail, e)
		if err != nil {
			return 0, err
		}
		if h != "" {
			hashes = append(hashes, h)
		}
	}
	if len(hashes) == 0 {
		return 0, nil
	}
	var users []model.User
	if err := d.db.Where("email_hash IN ? AND deleted_at IS NULL", hashes).Find(&users).Error; err != nil {
		return 0, err
	}
	for _, u := range users {
		row := model.AdminRole{UserID: u.ID, Role: model.RoleOperator}
		// 初期設定でも、権限の付与と同じ扱い(管理者は出品できないので、未売却の出品を取り消す)
		err := d.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
			_, err := cancelUnsoldListings(tx, u.ID)
			return err
		})
		if err != nil {
			return 0, err
		}
	}
	return len(users), nil
}
