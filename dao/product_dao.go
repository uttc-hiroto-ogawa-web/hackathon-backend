package dao

import (
	"errors"
	"fmt"

	"hackathon-backend/model"
	"hackathon-backend/util"

	"gorm.io/gorm"
)

// ProductFilter は商品一覧取得時の検索条件。
type ProductFilter struct {
	Category string
	Keyword  string
	// Status が空文字のときはステータスで絞り込まない(マイページの「出品した商品」用)。
	Status   model.ProductStatus
	SellerID uint
	// IncludeFlagged は不適切フラグ付きの商品も含めるか(本人の一覧のみtrue)。
	IncludeFlagged bool
	Page           int
	Limit          int
}

type ProductDAO interface {
	Create(product *model.Product) error
	// CreateWithImage は商品と画像を1トランザクションで保存し、product.ImageURL を設定する。
	CreateWithImage(product *model.Product, image *model.ProductImage) error
	FindByID(id uint) (*model.Product, error)
	FindImage(productID uint) (*model.ProductImage, error)
	List(filter ProductFilter) ([]model.Product, int64, error)
	ListLikedBy(userID uint, page, limit int) ([]model.Product, int64, error)
	Update(product *model.Product) error
	Delete(id uint) error
	// DeleteUnsold は売却済みでない場合だけ商品を削除し、削除できたかを返す。
	// 「status <> sold」を削除と同じ1文で判定するため、同時に購入されても購入記録が巻き添えで消えない。
	DeleteUnsold(id uint) (bool, error)
	UpdateStatus(id uint, status model.ProductStatus) error
	SetFlagged(id uint, flagged bool) error
	IncrementLikeCount(id uint, delta int) error
	// CountOnSaleBySeller は出品者の、販売中(未売却)の商品数。
	CountOnSaleBySeller(sellerID uint) (int64, error)
}

type productDAO struct {
	db *gorm.DB
}

func NewProductDAO(db *gorm.DB) ProductDAO {
	return &productDAO{db: db}
}

func normalizePaging(page, limit int) (int, int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	return page, limit, (page - 1) * limit
}

func (d *productDAO) Create(product *model.Product) error {
	return d.db.Omit("Seller").Create(product).Error
}

func (d *productDAO) CreateWithImage(product *model.Product, image *model.ProductImage) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Seller").Create(product).Error; err != nil {
			return err
		}
		if image == nil {
			return nil
		}
		image.ProductID = product.ID
		if err := tx.Create(image).Error; err != nil {
			return err
		}
		imageURL := fmt.Sprintf("/api/products/%d/image", product.ID)
		if err := tx.Model(&model.Product{}).Where("id = ?", product.ID).
			Update("image_url", imageURL).Error; err != nil {
			return err
		}
		product.ImageURL = imageURL
		return nil
	})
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

func (d *productDAO) FindImage(productID uint) (*model.ProductImage, error) {
	var image model.ProductImage
	err := d.db.Where("product_id = ?", productID).First(&image).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &image, nil
}

// List はフィルタ・ページネーション付きで商品を検索する。
// GORMのWhere("column = ?", value)形式を使うことで、ユーザー入力を安全にバインドする。
func (d *productDAO) List(filter ProductFilter) ([]model.Product, int64, error) {
	query := d.db.Model(&model.Product{})

	if !filter.IncludeFlagged {
		query = query.Where("is_flagged = ?", false)
	}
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
		like := "%" + util.EscapeLike(filter.Keyword) + "%"
		query = query.Where("(title LIKE ? OR description LIKE ?)", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	_, limit, offset := normalizePaging(filter.Page, filter.Limit)

	var products []model.Product
	err := query.Preload("Seller").
		Order("created_at DESC, id DESC").
		Limit(limit).Offset(offset).
		Find(&products).Error
	if err != nil {
		return nil, 0, err
	}

	return products, total, nil
}

// ListLikedBy は指定ユーザーが「いいね」した商品を、いいねした新しい順に返す。
func (d *productDAO) ListLikedBy(userID uint, page, limit int) ([]model.Product, int64, error) {
	query := d.db.Model(&model.Product{}).
		Joins("JOIN likes ON likes.product_id = products.id").
		Where("likes.user_id = ? AND products.is_flagged = ?", userID, false)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	_, limit, offset := normalizePaging(page, limit)

	var products []model.Product
	err := query.Select("products.*").Preload("Seller").
		Order("likes.created_at DESC, likes.id DESC").
		Limit(limit).Offset(offset).
		Find(&products).Error
	if err != nil {
		return nil, 0, err
	}
	return products, total, nil
}

func (d *productDAO) Update(product *model.Product) error {
	return d.db.Omit("Seller").Save(product).Error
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
		UpdateColumn("like_count", gorm.Expr("GREATEST(like_count + ?, 0)", delta)).Error
}

func (d *productDAO) DeleteUnsold(id uint) (bool, error) {
	res := d.db.Where("status <> ?", model.StatusSold).Delete(&model.Product{}, id)
	return res.RowsAffected > 0, res.Error
}

func (d *productDAO) CountOnSaleBySeller(sellerID uint) (int64, error) {
	var n int64
	err := d.db.Model(&model.Product{}).
		Where("seller_id = ? AND status = ?", sellerID, model.StatusOnSale).Count(&n).Error
	return n, err
}
