package dao

import (
	"errors"

	"flea-market-app/backend/model"

	"gorm.io/gorm"
)

type PurchaseDAO interface {
	Create(purchase *model.Purchase) error
	FindByID(id uint) (*model.Purchase, error)
	FindByProductID(productID uint) (*model.Purchase, error)
	ListByBuyer(buyerID uint, page, limit int) ([]model.Purchase, int64, error)
}

type purchaseDAO struct {
	db *gorm.DB
}

func NewPurchaseDAO(db *gorm.DB) PurchaseDAO {
	return &purchaseDAO{db: db}
}

func (d *purchaseDAO) Create(purchase *model.Purchase) error {
	return d.db.Create(purchase).Error
}

func (d *purchaseDAO) FindByID(id uint) (*model.Purchase, error) {
	var purchase model.Purchase
	err := d.db.Preload("Product").Preload("Buyer").First(&purchase, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &purchase, nil
}

func (d *purchaseDAO) FindByProductID(productID uint) (*model.Purchase, error) {
	var purchase model.Purchase
	err := d.db.Where("product_id = ?", productID).First(&purchase).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &purchase, nil
}

func (d *purchaseDAO) ListByBuyer(buyerID uint, page, limit int) ([]model.Purchase, int64, error) {
	query := d.db.Model(&model.Purchase{}).Where("buyer_id = ?", buyerID)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	var purchases []model.Purchase
	err := query.Preload("Product").Order("purchased_at DESC").
		Limit(limit).Offset(offset).Find(&purchases).Error
	if err != nil {
		return nil, 0, err
	}
	return purchases, total, nil
}
