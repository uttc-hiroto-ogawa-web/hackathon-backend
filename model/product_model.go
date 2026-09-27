package model

import "time"

type ProductStatus string

const (
	StatusOnSale ProductStatus = "on_sale"
	StatusSold   ProductStatus = "sold"
	// StatusHidden はAIによる不適切コンテンツ自動検出でフラグが立った際に使用。
	StatusHidden ProductStatus = "hidden"
)

// Product は出品された商品。
type Product struct {
	ID          uint          `gorm:"primaryKey" json:"id"`
	SellerID    uint          `gorm:"index;not null" json:"seller_id"`
	Seller      User          `gorm:"foreignKey:SellerID" json:"seller,omitempty"`
	Title       string        `gorm:"size:200;not null" json:"title"`
	Description string        `gorm:"type:text" json:"description"`
	Price       int           `gorm:"not null" json:"price"`
	Category    string        `gorm:"size:50;index" json:"category"`
	Condition   string        `gorm:"size:50" json:"condition"`
	ImageURL    string        `gorm:"size:512" json:"image_url"`
	Status      ProductStatus `gorm:"size:20;index;default:on_sale" json:"status"`
	// IsFlagged: Gemini APIによる画像/テキスト解析で不適切と判定された商品
	IsFlagged bool      `gorm:"default:false;index" json:"is_flagged"`
	LikeCount int       `gorm:"default:0" json:"like_count"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Product) TableName() string { return "products" }
