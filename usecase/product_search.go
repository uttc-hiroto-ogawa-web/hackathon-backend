package usecase

import (
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hackathon-backend/model"
)

const (
	maxSearchTermRunes = 50
	maxExcludeKeywords = 5
	// 検索の価格上限は出品上限とは別。上限を下げる前に出品された商品(20万円超)も検索で探せるようにする
	maxSearchPrice      = 10_000_000
	searchDateLayout    = "2006-01-02"
	maxSearchConditions = 5
)

// jst は出品日時の絞り込みで「その日」の範囲を決めるための日本時間(tzdataが無い実行環境でも動くよう固定オフセットを使う)。
var jst = time.FixedZone("JST", 9*60*60)

// RawProductSearch は、HTTPのクエリパラメータで受け取った文字列のままの検索条件。
type RawProductSearch struct {
	Keyword  string // keyword
	Exclude  string // exclude: 空白区切りで複数指定
	Category string // category
	// Condition は商品の状態をカンマ区切りで指定(例: "new,good")。
	Condition  string
	MinPrice   string // min_price
	MaxPrice   string // max_price
	ListedFrom string // listed_from: YYYY-MM-DD(日本時間)
	ListedTo   string // listed_to: YYYY-MM-DD(日本時間。その日を含む)
	Sort       string // sort: created_at | price | like_count
	Order      string // order: asc | desc
}

// ParseProductSearch はクエリの文字列を検証し、型付きの検索条件に変換する。
// キーワードだけ・カテゴリだけなど、他の項目が未入力でも使える(未指定の項目は絞り込まない)。
// 不正な値は *ValidationError(どの項目かを含む)を返す。
func ParseProductSearch(raw RawProductSearch) (model.ProductSearch, error) {
	search := model.DefaultProductSearch()

	keyword, err := parseSearchTerm("keyword", "検索キーワード", raw.Keyword)
	if err != nil {
		return search, err
	}
	search.Keyword = keyword

	// 除外キーワード: 空白(全角含む)区切り。重複は除く
	seen := map[string]bool{}
	for _, word := range strings.FieldsFunc(raw.Exclude, unicode.IsSpace) {
		term, err := parseSearchTerm("exclude", "除外キーワード", word)
		if err != nil {
			return search, err
		}
		if term == "" || seen[term] {
			continue
		}
		seen[term] = true
		search.ExcludeKeywords = append(search.ExcludeKeywords, term)
	}
	if len(search.ExcludeKeywords) > maxExcludeKeywords {
		return search, invalid("exclude", "除外キーワードは"+strconv.Itoa(maxExcludeKeywords)+"個までです。")
	}

	category := strings.TrimSpace(raw.Category)
	if category != "" && !allowedCategories[category] {
		return search, invalid("category", "カテゴリが不正です。")
	}
	search.Category = category

	// 商品の状態(複数選択)
	condSeen := map[string]bool{}
	for _, c := range strings.Split(raw.Condition, ",") {
		c = strings.TrimSpace(c)
		if c == "" || condSeen[c] {
			continue
		}
		if !allowedConditions[c] {
			return search, invalid("condition", "商品の状態が不正です。")
		}
		condSeen[c] = true
		search.Conditions = append(search.Conditions, c)
	}
	if len(search.Conditions) > maxSearchConditions {
		return search, invalid("condition", "商品の状態が不正です。")
	}

	if search.MinPrice, err = parseSearchPrice("min_price", "価格(下限)", raw.MinPrice); err != nil {
		return search, err
	}
	if search.MaxPrice, err = parseSearchPrice("max_price", "価格(上限)", raw.MaxPrice); err != nil {
		return search, err
	}
	if search.MinPrice != nil && search.MaxPrice != nil && *search.MinPrice > *search.MaxPrice {
		return search, invalid("max_price", "価格の上限は下限以上にしてください。")
	}

	from, err := parseSearchDate("listed_from", "出品日(開始)", raw.ListedFrom)
	if err != nil {
		return search, err
	}
	to, err := parseSearchDate("listed_to", "出品日(終了)", raw.ListedTo)
	if err != nil {
		return search, err
	}
	if from != nil && to != nil && from.After(*to) {
		return search, invalid("listed_to", "出品日の終了は開始以降にしてください。")
	}
	search.ListedFrom = from
	if to != nil {
		// 終了日を「含む」ので、翌日の0時未満までを範囲にする
		before := to.AddDate(0, 0, 1)
		search.ListedBefore = &before
	}

	switch key := model.ProductSortKey(strings.TrimSpace(raw.Sort)); key {
	case "":
	case model.SortByCreatedAt, model.SortByPrice, model.SortByLikeCount:
		search.SortBy = key
	default:
		return search, invalid("sort", "並べ替えの項目が不正です。")
	}
	switch order := model.SortOrder(strings.TrimSpace(raw.Order)); order {
	case "":
	case model.OrderAsc, model.OrderDesc:
		search.Order = order
	default:
		return search, invalid("order", "並べ替えの順序が不正です。")
	}
	return search, nil
}

// parseSearchTerm は検索語の長さと制御文字を検証する。
func parseSearchTerm(field, label, value string) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > maxSearchTermRunes {
		return "", invalid(field, label+"は"+strconv.Itoa(maxSearchTermRunes)+"文字以内で入力してください。")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", invalid(field, label+"に使用できない文字が含まれています。")
		}
	}
	return value, nil
}

func parseSearchPrice(field, label, value string) (*int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	// 半角数字のみ(符号・小数・指数表記・空白を許さない)
	for _, r := range value {
		if r < '0' || r > '9' {
			return nil, invalid(field, label+"は半角数字で入力してください。")
		}
	}
	n, err := strconv.Atoi(value)
	if err != nil || n > maxSearchPrice {
		return nil, invalid(field, label+"は"+strconv.Itoa(maxSearchPrice)+"円以下で入力してください。")
	}
	return &n, nil
}

func parseSearchDate(field, label, value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(searchDateLayout, value, jst)
	if err != nil {
		return nil, invalid(field, label+"はYYYY-MM-DDの形式で入力してください。")
	}
	return &t, nil
}
