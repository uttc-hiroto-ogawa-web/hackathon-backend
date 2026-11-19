package dao

import (
	"fmt"

	"hackathon-backend/model"
	"hackathon-backend/util"

	"gorm.io/gorm"
)

// sortColumns は並べ替えキーとカラム名の対応表(許可リスト)。ORDER BYにはここの値だけを使う。
var sortColumns = map[model.ProductSortKey]string{
	model.SortByCreatedAt: "created_at",
	model.SortByPrice:     "price",
	model.SortByLikeCount: "like_count",
}

// likePattern は検索語をLIKEのパターンにする。商品名・説明はXSS対策のためHTMLエスケープして保存しているので
// (usecase の CreateProduct)、検索語も同じ変換(SanitizeText)をかけてから、LIKEのワイルドカードをエスケープする。
func likePattern(term string) string {
	return "%" + util.EscapeLike(util.SanitizeText(term)) + "%"
}

// applyProductSearch は検索条件をクエリに反映する。table は商品テーブルの名前またはエイリアスで、
// コード内の定数だけを渡す(ユーザー入力は渡さない)。
// ユーザー入力(キーワード・価格・日時など)は全てプレースホルダでバインドし、
// LIKEのワイルドカード(% _ \)は EscapeLike でエスケープする。
func applyProductSearch(q *gorm.DB, table string, s model.ProductSearch) *gorm.DB {
	if s.Category != "" {
		q = q.Where(fmt.Sprintf("%s.category = ?", table), s.Category)
	}
	if s.Keyword != "" {
		like := likePattern(s.Keyword)
		q = q.Where(fmt.Sprintf("(%s.title LIKE ? OR %s.description LIKE ?)", table, table), like, like)
	}
	for _, word := range s.ExcludeKeywords {
		like := likePattern(word)
		// description は NULL になり得るため COALESCE で比較する(NULLだと NOT が真にならず除外が漏れる)
		q = q.Where(fmt.Sprintf("NOT (%s.title LIKE ? OR COALESCE(%s.description, '') LIKE ?)", table, table), like, like)
	}
	if len(s.Conditions) > 0 {
		// condition はMySQLの予約語なのでバッククォートで囲む
		q = q.Where(fmt.Sprintf("%s.`condition` IN ?", table), s.Conditions)
	}
	if s.MinPrice != nil {
		q = q.Where(fmt.Sprintf("%s.price >= ?", table), *s.MinPrice)
	}
	if s.MaxPrice != nil {
		q = q.Where(fmt.Sprintf("%s.price <= ?", table), *s.MaxPrice)
	}
	if s.ListedFrom != nil {
		q = q.Where(fmt.Sprintf("%s.created_at >= ?", table), *s.ListedFrom)
	}
	if s.ListedBefore != nil {
		q = q.Where(fmt.Sprintf("%s.created_at < ?", table), *s.ListedBefore)
	}
	return q
}

// productOrderClause は並べ替え指定をORDER BY句に変換する。許可リストにない値は既定(出品日時の新しい順)に戻す。
// 同じ値が並んでも順序が安定するよう、最後に id の降順を付ける。
func productOrderClause(table string, s model.ProductSearch) string {
	column, ok := sortColumns[s.SortBy]
	if !ok {
		column = sortColumns[model.SortByCreatedAt]
	}
	direction := "DESC"
	if s.Order == model.OrderAsc {
		direction = "ASC"
	}
	return fmt.Sprintf("%s.%s %s, %s.id DESC", table, column, direction, table)
}
