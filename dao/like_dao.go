package dao

import (
	"errors"

	"flea-market-app/backend/model"

	"gorm.io/gorm"
)

type LikeDAO interface {
	Create(like *model.Like) error
	Delete(userID, productID uint) error
	FindByUserAndProduct(userID, productID uint) (*model.Like, error)
	ListProductIDsByUser(userID uint) ([]uint, error)
}

type likeDAO struct {
	db *gorm.DB
}

func NewLikeDAO(db *gorm.DB) LikeDAO {
	return &likeDAO{db: db}
}

func (d *likeDAO) Create(like *model.Like) error {
	return d.db.Create(like).Error
}

func (d *likeDAO) Delete(userID, productID uint) error {
	return d.db.Where("user_id = ? AND product_id = ?", userID, productID).Delete(&model.Like{}).Error
}

func (d *likeDAO) FindByUserAndProduct(userID, productID uint) (*model.Like, error) {
	var like model.Like
	err := d.db.Where("user_id = ? AND product_id = ?", userID, productID).First(&like).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &like, nil
}

func (d *likeDAO) ListProductIDsByUser(userID uint) ([]uint, error) {
	var ids []uint
	err := d.db.Model(&model.Like{}).Where("user_id = ?", userID).Pluck("product_id", &ids).Error
	return ids, err
}
