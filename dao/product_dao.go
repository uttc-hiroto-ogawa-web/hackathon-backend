package dao

import (
	"errors"
	"fmt"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// ProductFilter は商品一覧取得時の検索条件。
type ProductFilter struct {
	// Search はキーワード・除外キーワード・カテゴリ・価格/日時/状態の絞り込みと並べ替え。
	model.ProductSearch
	// Status が空文字のときはステータスで絞り込まない(マイページの「出品した商品」用)。
	Status   model.ProductStatus
	SellerID uint
	// IncludeFlagged は不適切フラグ付きの商品も含めるか(本人の一覧のみtrue)。
	IncludeFlagged bool
	Page           int
	Limit          int
}

// NewListing は出品1件分の保存内容。Image / Video は任意。
type NewListing struct {
	Product      *model.Product
	Image        *model.ProductImage
	Video        *model.ProductVideo
	VideoDraftID string
	UserID       uint
}

type ProductDAO interface {
	Create(product *model.Product) error
	// CreateListing は商品・画像・動画を1トランザクションで保存し、product.ImageURL / HasVideo を設定する。
	// 動画の下書き(VideoDraftID)があれば、同じトランザクションで削除する(動画は商品に移る)。
	CreateListing(listing NewListing) error
	FindByID(id uint) (*model.Product, error)
	FindImage(productID uint) (*model.ProductImage, error)
	List(filter ProductFilter) ([]model.Product, int64, error)
	ListLikedBy(userID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error)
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

func (d *productDAO) CreateListing(l NewListing) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		product := l.Product
		product.HasVideo = l.Video != nil
		if err := tx.Omit("Seller").Create(product).Error; err != nil {
			return err
		}
		if l.Image != nil {
			l.Image.ProductID = product.ID
			if err := tx.Create(l.Image).Error; err != nil {
				return err
			}
			imageURL := fmt.Sprintf("/api/products/%d/image", product.ID)
			if err := tx.Model(&model.Product{}).Where("id = ?", product.ID).
				Update("image_url", imageURL).Error; err != nil {
				return err
			}
			product.ImageURL = imageURL
		}
		if l.Video != nil {
			l.Video.ProductID = product.ID
			if err := tx.Create(l.Video).Error; err != nil {
				return err
			}
		}
		if l.VideoDraftID != "" {
			if err := tx.Where("id = ? AND user_id = ?", l.VideoDraftID, l.UserID).Delete(&model.VideoDraft{}).Error; err != nil {
				return err
			}
		}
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
	if filter.SellerID != 0 {
		query = query.Where("seller_id = ?", filter.SellerID)
	}
	query = applyProductSearch(query, "products", filter.ProductSearch)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	_, limit, offset := normalizePaging(filter.Page, filter.Limit)

	var products []model.Product
	err := query.Preload("Seller").
		Order(productOrderClause("products", filter.ProductSearch)).
		Limit(limit).Offset(offset).
		Find(&products).Error
	if err != nil {
		return nil, 0, err
	}

	return products, total, nil
}

// ListLikedBy は指定ユーザーが「いいね」した商品を、検索条件で絞り込み・並べ替えて返す。
func (d *productDAO) ListLikedBy(userID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error) {
	query := d.db.Model(&model.Product{}).
		Joins("JOIN likes ON likes.product_id = products.id").
		Where("likes.user_id = ? AND products.is_flagged = ?", userID, false)
	query = applyProductSearch(query, "products", search)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	_, limit, offset := normalizePaging(page, limit)

	var products []model.Product
	err := query.Select("products.*").Preload("Seller").
		Order(productOrderClause("products", search)).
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
