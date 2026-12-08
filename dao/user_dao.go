package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// UserDAO はusersテーブルへのアクセスを抽象化する。
// GORMのプレースホルダ付きクエリを使うため、SQLインジェクションの心配はない。
type UserDAO interface {
	Create(user *model.User) error
	FindByFirebaseUID(uid string) (*model.User, error)
	FindByID(id uint) (*model.User, error)
	Update(user *model.User) error
	UpdateLastLogin(id uint) error
	UpdateLastActive(id uint) error
	// SaveAvatar はアップロード画像を保存(置き換え)し、users.avatar_url を avatarURL にする。
	SaveAvatar(userID uint, avatar *model.UserAvatar, avatarURL string) error
	FindAvatar(userID uint) (*model.UserAvatar, error)
	// DeleteAvatar はアップロード画像を削除し、users.avatar_url を空にする。
	DeleteAvatar(userID uint) error
	// MarkSalesSeen は「売れた商品」の最終確認時刻を現在時刻にする。
	MarkSalesSeen(userID uint) error
	// SetDeleted は退会(deleted=true)・復旧(false)の印を付け外しする。行も関連データも消さない。
	SetDeleted(userID uint, deleted bool) error
}

type userDAO struct {
	db *gorm.DB
}

func NewUserDAO(db *gorm.DB) UserDAO {
	return &userDAO{db: db}
}

func (d *userDAO) Create(user *model.User) error {
	// 検索用のハッシュ列(email_hash / username_hash)を、保存する値から作る
	if err := user.SyncBlindIndexes(); err != nil {
		return err
	}
	return d.db.Create(user).Error
}

func (d *userDAO) findOne(query string, arg interface{}) (*model.User, error) {
	var user model.User
	err := d.db.Where(query, arg).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (d *userDAO) FindByFirebaseUID(uid string) (*model.User, error) {
	return d.findOne("firebase_uid = ?", uid)
}

func (d *userDAO) FindByID(id uint) (*model.User, error) {
	return d.findOne("id = ?", id)
}

func (d *userDAO) Update(user *model.User) error {
	if err := user.SyncBlindIndexes(); err != nil {
		return err
	}
	return d.db.Save(user).Error
}

func (d *userDAO) UpdateLastLogin(id uint) error {
	now := time.Now()
	return d.db.Model(&model.User{}).Where("id = ?", id).
		Updates(map[string]interface{}{"last_login_at": now, "last_active_at": now}).Error
}

func (d *userDAO) UpdateLastActive(id uint) error {
	return d.db.Model(&model.User{}).Where("id = ?", id).
		Update("last_active_at", time.Now()).Error
}

func (d *userDAO) SaveAvatar(userID uint, avatar *model.UserAvatar, avatarURL string) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		var existing model.UserAvatar
		err := tx.Where("user_id = ?", userID).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			avatar.UserID = userID
			if err := tx.Create(avatar).Error; err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := tx.Model(&model.UserAvatar{}).Where("id = ?", existing.ID).
				Updates(map[string]interface{}{"mime_type": avatar.MimeType, "data": avatar.Data}).Error; err != nil {
				return err
			}
		}
		return tx.Model(&model.User{}).Where("id = ?", userID).Update("avatar_url", avatarURL).Error
	})
}

func (d *userDAO) FindAvatar(userID uint) (*model.UserAvatar, error) {
	var avatar model.UserAvatar
	err := d.db.Where("user_id = ?", userID).First(&avatar).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &avatar, nil
}

func (d *userDAO) DeleteAvatar(userID uint) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&model.UserAvatar{}).Error; err != nil {
			return err
		}
		return tx.Model(&model.User{}).Where("id = ?", userID).Update("avatar_url", "").Error
	})
}

func (d *userDAO) MarkSalesSeen(userID uint) error {
	return d.db.Model(&model.User{}).Where("id = ?", userID).
		Update("sales_seen_at", time.Now()).Error
}

func (d *userDAO) SetDeleted(userID uint, deleted bool) error {
	var value interface{}
	if deleted {
		value = time.Now()
	}
	return d.db.Model(&model.User{}).Where("id = ?", userID).Update("deleted_at", value).Error
}
