package model

import (
	"time"

	"hackathon-backend/secure"
)

type PurchaseStatus string

const (
	PurchaseCompleted PurchaseStatus = "completed"
	PurchaseCancelled PurchaseStatus = "cancelled"
)

// Purchase は購入フロー(決済API連携なし、購入確定の記録のみ)。
type Purchase struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	ProductID uint           `gorm:"uniqueIndex;not null" json:"product_id"`
	Product   Product        `gorm:"foreignKey:ProductID" json:"product,omitempty"`
	BuyerID   uint           `gorm:"index;not null" json:"buyer_id"`
	Buyer     User           `gorm:"foreignKey:BuyerID" json:"-"`
	Status    PurchaseStatus `gorm:"size:20;default:completed" json:"status"`
	// ShippingAddress(配送先住所)は個人情報なので、DBには暗号化して保存する。
	ShippingAddress secure.Text `gorm:"type:varchar(512)" json:"shipping_address"`
	PurchasedAt     time.Time   `json:"purchased_at"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

func (Purchase) TableName() string { return "purchases" }
