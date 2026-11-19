package pricing

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"
)

// SourceResult は1サイト分の結果。
type SourceResult struct {
	Source       string        `json:"source"`
	Label        string        `json:"label"`
	Status       string        `json:"status"` // ok / not_configured / error / no_match
	Searched     int           `json:"searched"`
	Matched      int           `json:"matched"`
	Distribution *Distribution `json:"distribution,omitempty"`
}

// Result は価格分布の分析結果全体。
type Result struct {
	Query        string         `json:"query"`
	Sources      []SourceResult `json:"sources"`
	Combined     *Distribution  `json:"combined,omitempty"`
	AnalyzedAt   time.Time      `json:"analyzed_at"`
	ImageChecked bool           `json:"image_checked"`
}

// Service は、各サイトで検索→画像照合→分布作成までを行う。
type Service struct {
	Sources []Source
	Matcher *Matcher
	Bins    int
}

const maxQueryRunes = 100

// Analyze は query で検索し、refImage と同じ商品と判定された価格から分布を作る。
func (s *Service) Analyze(ctx context.Context, query string, ref Image) (*Result, error) {
	query = strings.TrimSpace(query)
	if r := []rune(query); len(r) > maxQueryRunes {
		query = string(r[:maxQueryRunes])
	}
	if query == "" {
		return nil, errors.New("pricing: empty query")
	}
	bins := s.Bins
	if bins <= 0 {
		bins = 10
	}

	res := &Result{Query: query, AnalyzedAt: time.Now(), ImageChecked: true}
	var allPrices []int
	usable := 0
	matchFailed := 0

	for _, src := range s.Sources {
		sr := SourceResult{Source: src.ID(), Label: src.Label()}
		if !src.Configured() {
			sr.Status = "not_configured"
			res.Sources = append(res.Sources, sr)
			continue
		}
		usable++
		cands, err := src.Search(ctx, query, PerSourceLimit)
		if err != nil {
			log.Printf("pricing: source %s search failed: %v", src.ID(), err)
			sr.Status = "error"
			res.Sources = append(res.Sources, sr)
			continue
		}
		// 異常な価格・画像の無い候補は除く
		valid := cands[:0:0]
		for _, c := range cands {
			if validPrice(c.Price) && c.ImageURL != "" {
				valid = append(valid, c)
			}
		}
		sr.Searched = len(valid)
		kept, err := s.Matcher.Filter(ctx, ref, valid)
		if err != nil {
			matchFailed++
			sr.Status = "error"
			res.Sources = append(res.Sources, sr)
			continue
		}
		sr.Matched = len(kept)
		prices := make([]int, 0, len(kept))
		for _, c := range kept {
			prices = append(prices, c.Price)
		}
		if len(prices) == 0 {
			sr.Status = "no_match"
		} else {
			sr.Status = "ok"
			sr.Distribution = BuildDistribution(prices, bins)
			allPrices = append(allPrices, prices...)
		}
		res.Sources = append(res.Sources, sr)
	}

	if usable == 0 {
		return nil, ErrNoSources
	}
	if matchFailed == usable {
		return nil, ErrMatchUnavailable
	}
	res.Combined = BuildDistribution(allPrices, bins)
	return res, nil
}
