package test

import (
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseProductSearch_Defaults(t *testing.T) {
	s, err := usecase.ParseProductSearch(usecase.RawProductSearch{})
	require.NoError(t, err)
	assert.Equal(t, model.SortByCreatedAt, s.SortBy)
	assert.Equal(t, model.OrderDesc, s.Order) // 既定: 出品日時の新しい順
	assert.Empty(t, s.Keyword)
}

// キーワードだけ・カテゴリだけでも検索できる。
func TestParseProductSearch_KeywordOnlyAndCategoryOnly(t *testing.T) {
	s, err := usecase.ParseProductSearch(usecase.RawProductSearch{Keyword: " 本棚 "})
	require.NoError(t, err)
	assert.Equal(t, "本棚", s.Keyword)

	s, err = usecase.ParseProductSearch(usecase.RawProductSearch{Category: "book"})
	require.NoError(t, err)
	assert.Equal(t, "book", s.Category)
}

func TestParseProductSearch_Exclude(t *testing.T) {
	s, err := usecase.ParseProductSearch(usecase.RawProductSearch{Exclude: "傷　汚れ 傷"}) // 全角空白・重複
	require.NoError(t, err)
	assert.Equal(t, []string{"傷", "汚れ"}, s.ExcludeKeywords)

	_, err = usecase.ParseProductSearch(usecase.RawProductSearch{Exclude: "a b c d e f"})
	assert.Error(t, err) // 6個は多すぎる
}

func TestParseProductSearch_Filters(t *testing.T) {
	s, err := usecase.ParseProductSearch(usecase.RawProductSearch{
		Condition: "new,good,new", MinPrice: "100", MaxPrice: "5000",
		ListedFrom: "2026-11-01", ListedTo: "2026-11-30", Sort: "price", Order: "asc",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"new", "good"}, s.Conditions)
	assert.Equal(t, 100, *s.MinPrice)
	assert.Equal(t, 5000, *s.MaxPrice)
	assert.Equal(t, model.SortByPrice, s.SortBy)
	assert.Equal(t, model.OrderAsc, s.Order)
	// 終了日は「その日を含む」= 翌日0時(日本時間)未満
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, s.ListedBefore.Location()), *s.ListedBefore)
	assert.True(t, s.ListedFrom.Before(*s.ListedBefore))
}

func TestParseProductSearch_Invalid(t *testing.T) {
	cases := map[string]usecase.RawProductSearch{
		"長すぎるキーワード":   {Keyword: strings.Repeat("あ", 51)},
		"制御文字":        {Keyword: "a\x00b"},
		"不正カテゴリ":      {Category: "'; DROP TABLE products;--"},
		"不正な状態":       {Condition: "new,broken"},
		"価格に符号":       {MinPrice: "-1"},
		"価格に小数":       {MaxPrice: "1.5"},
		"価格が大きすぎる":    {MaxPrice: "99999999999"},
		"下限が上限より大きい":  {MinPrice: "500", MaxPrice: "100"},
		"不正な日付":       {ListedFrom: "2026/11/01"},
		"日付の前後が逆":     {ListedFrom: "2026-12-01", ListedTo: "2026-11-01"},
		"SQLを並べ替えに指定": {Sort: "price; DROP TABLE products"},
		"不正な順序":       {Order: "sideways"},
	}
	for name, raw := range cases {
		_, err := usecase.ParseProductSearch(raw)
		assert.Error(t, err, name)
		var ve *usecase.ValidationError
		assert.ErrorAs(t, err, &ve, name)
	}
}
