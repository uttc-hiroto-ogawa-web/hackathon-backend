package dao

import (
	"errors"

	"hackathon-backend/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PriceDAO interface {
	FindByProduct(productID uint) (*model.PriceSnapshot, error)
	Upsert(snapshot *model.PriceSnapshot) error
}

type priceDAO struct{ db *gorm.DB }

func NewPriceDAO(db *gorm.DB) PriceDAO { return &priceDAO{db: db} }

func (d *priceDAO) FindByProduct(productID uint) (*model.PriceSnapshot, error) {
	var s model.PriceSnapshot
	err := d.db.Where("product_id = ?", productID).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// Upsert は product_id が重複したら内容を更新する。
func (d *priceDAO) Upsert(s *model.PriceSnapshot) error {
	return d.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "product_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"result_json", "analyzed_at"}),
	}).Create(s).Error
}
