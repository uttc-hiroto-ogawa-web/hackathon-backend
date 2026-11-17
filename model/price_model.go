package model

import "time"

// PriceSnapshot は、商品ごとの価格分布の分析結果の保存(キャッシュ)。
// 外部の商品検索APIとAI(画像照合)の利用量を抑えるため、有効期間内は再計算せずこれを返す。
type PriceSnapshot struct {
	ID         uint      `gorm:"primaryKey" json:"-"`
	ProductID  uint      `gorm:"uniqueIndex;not null" json:"-"`
	ResultJSON string    `gorm:"type:mediumtext;not null" json:"-"`
	AnalyzedAt time.Time `gorm:"index" json:"-"`
}

func (PriceSnapshot) TableName() string { return "price_snapshots" }
