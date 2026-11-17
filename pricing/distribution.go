package pricing

import (
	"math"
	"sort"
)

// Stats は価格の要約統計。
type Stats struct {
	Count  int `json:"count"`
	Min    int `json:"min"`
	P25    int `json:"p25"`
	Median int `json:"median"`
	P75    int `json:"p75"`
	Max    int `json:"max"`
	Mean   int `json:"mean"`
}

// Bin は価格帯(From以上To未満。最後の帯だけTo以下)ごとの件数。
type Bin struct {
	From  int `json:"from"`
	To    int `json:"to"`
	Count int `json:"count"`
}

// Distribution は価格分布(要約統計とヒストグラム)。
type Distribution struct {
	Stats Stats `json:"stats"`
	Bins  []Bin `json:"bins"`
}

// BuildDistribution は価格の一覧から分布を作る。pricesが空なら nil。
func BuildDistribution(prices []int, binCount int) *Distribution {
	if len(prices) == 0 {
		return nil
	}
	if binCount < 1 {
		binCount = 10
	}
	sorted := append([]int(nil), prices...)
	sort.Ints(sorted)

	sum := 0
	for _, p := range sorted {
		sum += p
	}
	n := len(sorted)
	stats := Stats{
		Count:  n,
		Min:    sorted[0],
		Max:    sorted[n-1],
		P25:    percentile(sorted, 0.25),
		Median: percentile(sorted, 0.5),
		P75:    percentile(sorted, 0.75),
		Mean:   int(math.Round(float64(sum) / float64(n))),
	}

	// 全て同じ価格なら1つの帯にまとめる
	if stats.Min == stats.Max {
		return &Distribution{Stats: stats, Bins: []Bin{{From: stats.Min, To: stats.Max, Count: n}}}
	}

	width := int(math.Ceil(float64(stats.Max-stats.Min) / float64(binCount)))
	if width < 1 {
		width = 1
	}
	bins := make([]Bin, binCount)
	for i := range bins {
		bins[i].From = stats.Min + i*width
		bins[i].To = stats.Min + (i+1)*width
	}
	for _, p := range sorted {
		idx := (p - stats.Min) / width
		if idx >= binCount {
			idx = binCount - 1
		}
		bins[idx].Count++
	}
	// 最後の帯の上端は最大価格に揃える
	if bins[binCount-1].To > stats.Max {
		bins[binCount-1].To = stats.Max
	}
	return &Distribution{Stats: stats, Bins: bins}
}

// percentile は昇順にソート済みの値から、線形補間でパーセンタイル(0〜1)を求める。
func percentile(sorted []int, q float64) int {
	if len(sorted) == 1 {
		return sorted[0]
	}
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return int(math.Round(float64(sorted[lo])*(1-frac) + float64(sorted[hi])*frac))
}
