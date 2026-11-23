package model

import "time"

// ProductView は「ログイン済みユーザーが、商品詳細ページを見た」記録。アクセス数ランキングの元になる。
// 同じユーザーが同じ商品を同じ日(日本時間)に何度見ても1件(ユニーク制約)。連打で順位を操作されないようにするため。
type ProductView struct {
	ID        uint   `gorm:"primaryKey"`
	ProductID uint   `gorm:"not null;uniqueIndex:uq_product_views_day"`
	UserID    uint   `gorm:"not null;uniqueIndex:uq_product_views_day"`
	ViewDate  string `gorm:"size:10;not null;uniqueIndex:uq_product_views_day"` // YYYY-MM-DD(日本時間)
	CreatedAt time.Time
}

func (ProductView) TableName() string { return "product_views" }
