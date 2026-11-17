// Package pricing は、出品しようとする商品(または出品済みの商品)の「インターネット上の価格分布」を作る。
//
// 価格は各サイトの公式の商品検索APIから取得する(スクレイピングはしない)。
// 商品名だけの検索では「別の商品(付属品・類似品・別型番など)の価格を混ぜて価格を誤認させる」ことができてしまうため、
// 検索結果の商品画像を出品商品の画像とGeminiで照合し、同じ商品と判定されたものだけを集計に使う。
//
// 外部サイトから受け取った値(商品名・画像URL)は全て信頼しない:
//   - 画像URLは https かつ許可ドメインのみ取得する(SSRF対策。imagefetch.go)
//   - 商品名はAIへ渡すが「データ」として扱わせる(指示には従わせない。matcher.go)
//   - 価格は妥当な範囲の整数だけを使う
package pricing

import (
	"context"
	"errors"
)

// Candidate は検索結果の1商品。
type Candidate struct {
	Source   string // 取得元の識別子(例: "rakuten")
	Title    string
	Price    int
	ImageURL string
	ItemURL  string
}

// Source は1つの商品検索API。
type Source interface {
	// ID は識別子(例: "rakuten")、Label は画面表示名(例: "楽天市場")。
	ID() string
	Label() string
	// Configured は認証情報が設定済みか。未設定のサイトは検索せず「未設定」と報告する。
	Configured() bool
	// Search は query で検索した上位 limit 件(関連度順)を返す。
	Search(ctx context.Context, query string, limit int) ([]Candidate, error)
}

// Image は照合に使う画像。
type Image struct {
	Data     []byte
	MimeType string
}

// Generator は、画像とテキストを渡してJSONの応答を得るAI。ai.GeminiClient をusecase層で包んで渡す。
type Generator interface {
	GenerateJSON(ctx context.Context, system, prompt string, images []Image) (string, error)
}

var (
	// ErrNoSources は、利用できる取得元(認証情報が設定済みのサイト)が1つも無いことを表す。
	ErrNoSources = errors.New("pricing: no price source is configured")
	// ErrMatchUnavailable は、画像照合(AI)が全て失敗し、価格分布を作れなかったことを表す。
	ErrMatchUnavailable = errors.New("pricing: image matching failed")
)

const (
	// 1サイトあたり取得・照合する上限(上位100商品)
	PerSourceLimit = 100
	// 妥当な価格の範囲(これ以外は外れ値・異常値として捨てる)
	minValidPrice = 1
	maxValidPrice = 100_000_000
)

func validPrice(p int) bool { return p >= minValidPrice && p <= maxValidPrice }
