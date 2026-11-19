package model

import "time"

// ProductSortKey は商品一覧の並べ替えキー。DBのカラム名は dao 側の許可リストで対応付け、
// ユーザー入力をそのままSQLに使うことはない。
type ProductSortKey string

const (
	SortByCreatedAt ProductSortKey = "created_at" // 出品日時
	SortByPrice     ProductSortKey = "price"      // 商品価格
	SortByLikeCount ProductSortKey = "like_count" // いいね数
)

// SortOrder は昇順・降順。
type SortOrder string

const (
	OrderAsc  SortOrder = "asc"
	OrderDesc SortOrder = "desc"
)

// ProductSearch は商品の検索条件(トップ・出品者ページ・マイページの各リストで共通)。
// 値の検証・正規化は usecase.ParseProductSearch が行い、dao はこの構造体を安全なSQLに変換するだけ。
type ProductSearch struct {
	// Keyword は商品名・説明に含まれる語。ExcludeKeywords は含まれていてはいけない語(AND条件)。
	Keyword         string
	ExcludeKeywords []string
	Category        string
	// Conditions は商品の状態(いずれかに一致)。空なら絞り込まない。
	Conditions []string
	// MinPrice / MaxPrice は価格の範囲(円、両端を含む)。nilなら指定なし。
	MinPrice *int
	MaxPrice *int
	// ListedFrom は出品日時の下限(含む)、ListedBefore は上限(含まない)。
	ListedFrom   *time.Time
	ListedBefore *time.Time

	SortBy ProductSortKey
	Order  SortOrder
}

// DefaultProductSearch は並べ替えの既定値(出品日時の新しい順)を入れた検索条件。
func DefaultProductSearch() ProductSearch {
	return ProductSearch{SortBy: SortByCreatedAt, Order: OrderDesc}
}
