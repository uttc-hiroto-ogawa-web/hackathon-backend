package dao

import (
	"errors"

	"flea-market-app/backend/model"

	"gorm.io/gorm"
)

// ProductFilter は商品一覧取得時の検索条件。
type ProductFilter struct {
	Category string
	Keyword  string
	Status   model.ProductStatus
	SellerID uint
	Page     int
	Limit    int
}

type ProductDAO interface {
	Create(product *model.Product) error
	FindByID(id uint) (*model.Product, error)
	List(filter ProductFilter) ([]model.Product, int64, error)
	Update(product *model.Product) error
	Delete(id uint) error
	UpdateStatus(id uint, status model.ProductStatus) error
	SetFlagged(id uint, flagged bool) error
	IncrementLikeCount(id uint, delta int) error
}

type productDAO struct {
	db *gorm.DB
}

func NewProductDAO(db *gorm.DB) ProductDAO {
	return &productDAO{db: db}
}

func (d *productDAO) Create(product *model.Product) error {
	return d.db.Create(product).Error
}

func (d *productDAO) FindByID(id uint) (*model.Product, error) {
	var product model.Product
	err := d.db.Preload("Seller").First(&product, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &product, nil
}

// List はフィルタ・ページネーション付きで商品を検索する。
// GORMのWhere("column = ?", value)形式を使うことで、ユーザー入力を安全にバインドする。
func (d *productDAO) List(filter ProductFilter) ([]model.Product, int64, error) {
	query := d.db.Model(&model.Product{}).Where("is_flagged = ?", false)

	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Category != "" {
		query = query.Where("category = ?", filter.Category)
	}
	if filter.SellerID != 0 {
		query = query.Where("seller_id = ?", filter.SellerID)
	}
	if filter.Keyword != "" {
		like := "%" + filter.Keyword + "%"
		query = query.Where("title LIKE ? OR description LIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	var products []model.Product
	err := query.Preload("Seller").
		Order("created_at DESC").
		Limit(limit).Offset(offset).
		Find(&products).Error
	if err != nil {
		return nil, 0, err
	}

	return products, total, nil
}

func (d *productDAO) Update(product *model.Product) error {
	return d.db.Save(product).Error
}

func (d *productDAO) Delete(id uint) error {
	return d.db.Delete(&model.Product{}, id).Error
}

func (d *productDAO) UpdateStatus(id uint, status model.ProductStatus) error {
	return d.db.Model(&model.Product{}).Where("id = ?", id).Update("status", status).Error
}

func (d *productDAO) SetFlagged(id uint, flagged bool) error {
	return d.db.Model(&model.Product{}).Where("id = ?", id).Update("is_flagged", flagged).Error
}

func (d *productDAO) IncrementLikeCount(id uint, delta int) error {
	return d.db.Model(&model.Product{}).Where("id = ?", id).
		UpdateColumn("like_count", gorm.Expr("like_count + ?", delta)).Error
}
