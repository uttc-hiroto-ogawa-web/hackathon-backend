package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

type PurchaseDAO interface {
	Create(purchase *model.Purchase) error
	FindByID(id uint) (*model.Purchase, error)
	FindByProductID(productID uint) (*model.Purchase, error)
	ListByBuyer(buyerID uint, page, limit int) ([]model.Purchase, int64, error)
	// ListBySeller は、出品者の商品が売れた記録(購入者名・配送先付き)を新しい順に返す。
	ListBySeller(sellerID uint, page, limit int) ([]SaleSummary, int64, error)
	// CountSoldSince は since より後に売れた出品者の商品数(sinceがnilなら全件)。
	CountSoldSince(sellerID uint, since *time.Time) (int64, error)
}

// SaleSummary は出品者向け「売れた商品」の1件。配送先住所は出品者本人にだけ返す。
type SaleSummary struct {
	PurchaseID      uint      `json:"purchase_id"`
	ProductID       uint      `json:"product_id"`
	ProductTitle    string    `json:"product_title"`
	Price           int       `json:"price"`
	ImageURL        string    `json:"image_url"`
	BuyerID         uint      `json:"buyer_id"`
	BuyerName       string    `json:"buyer_name"`
	BuyerDeleted    bool      `json:"buyer_deleted"` // 購入者が退会済みか(取引の記録は残る)
	ShippingAddress string    `json:"shipping_address"`
	PurchasedAt     time.Time `json:"purchased_at"`
	IsNew           bool      `json:"is_new" gorm:"-"`
}

type purchaseDAO struct {
	db *gorm.DB
}

func NewPurchaseDAO(db *gorm.DB) PurchaseDAO {
	return &purchaseDAO{db: db}
}

func (d *purchaseDAO) Create(purchase *model.Purchase) error {
	return d.db.Omit("Product", "Buyer").Create(purchase).Error
}

func (d *purchaseDAO) FindByID(id uint) (*model.Purchase, error) {
	var purchase model.Purchase
	err := d.db.Preload("Product").First(&purchase, id).Error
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

	_, limit, offset := normalizePaging(page, limit)

	var purchases []model.Purchase
	err := query.Preload("Product").Order("purchased_at DESC, id DESC").
		Limit(limit).Offset(offset).Find(&purchases).Error
	if err != nil {
		return nil, 0, err
	}
	return purchases, total, nil
}

func (d *purchaseDAO) salesQuery(sellerID uint) *gorm.DB {
	return d.db.Table("purchases AS pu").
		Joins("JOIN products pr ON pr.id = pu.product_id").
		Joins("JOIN users bu ON bu.id = pu.buyer_id").
		Where("pr.seller_id = ?", sellerID)
}

func (d *purchaseDAO) ListBySeller(sellerID uint, page, limit int) ([]SaleSummary, int64, error) {
	var total int64
	if err := d.salesQuery(sellerID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	_, limit, offset := normalizePaging(page, limit)

	var items []SaleSummary
	err := d.salesQuery(sellerID).
		Select("pu.id AS purchase_id, pr.id AS product_id, pr.title AS product_title, pr.price AS price, " +
			"pr.image_url AS image_url, bu.id AS buyer_id, bu.username AS buyer_name, (bu.deleted_at IS NOT NULL) AS buyer_deleted, " +
			"pu.shipping_address AS shipping_address, pu.purchased_at AS purchased_at").
		Order("pu.purchased_at DESC, pu.id DESC").
		Limit(limit).Offset(offset).
		Scan(&items).Error
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (d *purchaseDAO) CountSoldSince(sellerID uint, since *time.Time) (int64, error) {
	q := d.salesQuery(sellerID)
	if since != nil {
		q = q.Where("pu.purchased_at > ?", *since)
	}
	var n int64
	err := q.Count(&n).Error
	return n, err
}
