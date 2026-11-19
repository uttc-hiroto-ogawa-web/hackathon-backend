package model

import (
	"time"

	"gorm.io/gorm"
)

type ProductStatus string

const (
	StatusOnSale ProductStatus = "on_sale"
	StatusSold   ProductStatus = "sold"
	// StatusHidden は管理上の非表示用に予約。
	StatusHidden ProductStatus = "hidden"
)

// Product は出品された商品。
type Product struct {
	ID       uint `gorm:"primaryKey" json:"id"`
	SellerID uint `gorm:"index;not null" json:"seller_id"`
	// Seller はPreload用。JSONには出さず、公開用の SellerInfo(AfterFindで設定)だけを返す。
	Seller      User        `gorm:"foreignKey:SellerID" json:"-"`
	SellerInfo  *PublicUser `gorm:"-" json:"seller,omitempty"`
	Title       string      `gorm:"size:200;not null" json:"title"`
	Description string      `gorm:"type:text" json:"description"`
	Price       int         `gorm:"not null" json:"price"`
	Category    string      `gorm:"size:50;index" json:"category"`
	Condition   string      `gorm:"size:50" json:"condition"`
	ImageURL    string      `gorm:"size:512" json:"image_url"`
	// HasVideo は短縮済みの商品動画があるか。動画の実体は ProductVideo(一覧には含めず、商品詳細ページだけが読み込む)。
	HasVideo bool          `gorm:"not null;default:false" json:"has_video"`
	Status   ProductStatus `gorm:"size:20;index;default:on_sale" json:"status"`
	// IsFlagged: Gemini APIによる画像/テキスト解析で不適切と判定された商品
	IsFlagged bool      `gorm:"default:false;index" json:"is_flagged"`
	LikeCount int       `gorm:"default:0" json:"like_count"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Product) TableName() string { return "products" }

// AfterFind はPreloadされた出品者から公開用情報(ユーザー名・アイコンのみ)を作る。
func (p *Product) AfterFind(_ *gorm.DB) error {
	if p.Seller.ID != 0 {
		pub := p.Seller.ToPublic()
		p.SellerInfo = &pub
	}
	return nil
}

// ProductImage は商品画像の実体。外部ストレージを使わず、DB(MEDIUMBLOB)に保存する。
// 配信は GET /api/products/:id/image。
type ProductImage struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	ProductID uint      `gorm:"uniqueIndex;not null" json:"-"`
	MimeType  string    `gorm:"size:50;not null" json:"-"`
	Data      []byte    `gorm:"type:mediumblob;not null" json:"-"`
	CreatedAt time.Time `json:"-"`
}

func (ProductImage) TableName() string { return "product_images" }
