package dao

import (
	"hackathon-backend/model"

	"gorm.io/gorm"
)

// RankingKind はランキングの種類。
type RankingKind string

const (
	RankingViews RankingKind = "views" // 出品者以外のログイン済みユーザーによる、商品ページのアクセス数
	RankingLikes RankingKind = "likes" // 出品者以外のログイン済みユーザーによる、いいね数
)

// RankedProduct は、順位づけされた商品と、その集計値(アクセス数またはいいね数)。
type RankedProduct struct {
	Product model.Product
	Count   int64
}

type RankingDAO interface {
	// RecordView は商品ページのアクセスを記録する(同じユーザー・商品・日は1件)。
	RecordView(productID, userID uint, date string) error
	// Top は、販売中の商品の上位 limit 件を返す。出品者本人の操作は数えない。
	Top(kind RankingKind, limit int) ([]RankedProduct, error)
}

type rankingDAO struct{ db *gorm.DB }

func NewRankingDAO(db *gorm.DB) RankingDAO { return &rankingDAO{db: db} }

func (d *rankingDAO) RecordView(productID, userID uint, date string) error {
	// 既にある(同じ日の2回目以降)場合は無視する。値はすべてプレースホルダで渡す。
	return d.db.Exec(
		"INSERT IGNORE INTO product_views (product_id, user_id, view_date, created_at) VALUES (?, ?, ?, NOW(6))",
		productID, userID, date,
	).Error
}

// rankingQueries は種類ごとのSQL。種類は呼び出し側で固定の値に限定している(ユーザー入力をSQLに連結しない)。
var rankingQueries = map[RankingKind]string{
	RankingViews: `
		SELECT p.id AS product_id, COUNT(*) AS score
		FROM product_views v
		JOIN products p ON p.id = v.product_id
		WHERE p.status = ? AND p.is_flagged = 0 AND v.user_id <> p.seller_id
		GROUP BY p.id, p.created_at
		ORDER BY score DESC, p.created_at DESC, p.id DESC
		LIMIT ?`,
	RankingLikes: `
		SELECT p.id AS product_id, COUNT(*) AS score
		FROM likes l
		JOIN products p ON p.id = l.product_id
		WHERE p.status = ? AND p.is_flagged = 0 AND l.user_id <> p.seller_id
		GROUP BY p.id, p.created_at
		ORDER BY score DESC, p.created_at DESC, p.id DESC
		LIMIT ?`,
}

func (d *rankingDAO) Top(kind RankingKind, limit int) ([]RankedProduct, error) {
	query, ok := rankingQueries[kind]
	if !ok {
		return nil, gorm.ErrInvalidData
	}
	var rows []struct {
		ProductID uint
		Score     int64
	}
	if err := d.db.Raw(query, model.StatusOnSale, limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ProductID)
	}
	var products []model.Product
	if err := d.db.Preload("Seller").Where("id IN ?", ids).Find(&products).Error; err != nil {
		return nil, err
	}
	byID := make(map[uint]model.Product, len(products))
	for _, p := range products {
		byID[p.ID] = p
	}
	out := make([]RankedProduct, 0, len(rows))
	for _, r := range rows { // 順位の順を保つ
		if p, ok := byID[r.ProductID]; ok {
			out = append(out, RankedProduct{Product: p, Count: r.Score})
		}
	}
	return out, nil
}
