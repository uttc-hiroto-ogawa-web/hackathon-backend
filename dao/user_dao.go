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
	FindByEmail(email string) (*model.User, error)
	Update(user *model.User) error
	UpdateLastLogin(id uint) error
	UpdateLastActive(id uint) error
}

type userDAO struct {
	db *gorm.DB
}

func NewUserDAO(db *gorm.DB) UserDAO {
	return &userDAO{db: db}
}

func (d *userDAO) Create(user *model.User) error {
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

func (d *userDAO) FindByEmail(email string) (*model.User, error) {
	return d.findOne("email = ?", email)
}

func (d *userDAO) FindByID(id uint) (*model.User, error) {
	return d.findOne("id = ?", id)
}

func (d *userDAO) Update(user *model.User) error {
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
