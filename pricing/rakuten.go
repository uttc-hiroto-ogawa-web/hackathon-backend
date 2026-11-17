package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Rakuten は楽天市場 商品検索API(楽天ウェブサービス)。
// 2026年の新仕様に合わせ、applicationId と accessKey の両方を送る。アプリ登録で指定した「許可されたWebサイト」と
// 同じURLをRefererとして送る必要がある(サーバーから呼ぶため、設定値 RAKUTEN_REFERER で指定する)。
type Rakuten struct {
	ApplicationID string
	AccessKey     string
	Referer       string
	Endpoint      string
	HTTPClient    *http.Client
	// PageInterval はページ間の待ち時間(APIは1秒に1リクエストまで)
	PageInterval time.Duration
}

func (r *Rakuten) ID() string    { return "rakuten" }
func (r *Rakuten) Label() string { return "楽天市場" }
func (r *Rakuten) Configured() bool {
	return r.ApplicationID != "" && r.AccessKey != "" && r.Endpoint != ""
}

const rakutenHitsPerPage = 30 // APIの1ページの最大件数

func (r *Rakuten) Search(ctx context.Context, query string, limit int) ([]Candidate, error) {
	client := r.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	interval := r.PageInterval
	if interval == 0 {
		interval = 1100 * time.Millisecond
	}

	var out []Candidate
	pages := (limit + rakutenHitsPerPage - 1) / rakutenHitsPerPage
	for page := 1; page <= pages && len(out) < limit; page++ {
		if page > 1 {
			select {
			case <-ctx.Done():
				return out, ctx.Err()
			case <-time.After(interval):
			}
		}
		items, err := r.fetchPage(ctx, client, query, page)
		if err != nil {
			if len(out) > 0 {
				return out, nil // 途中のページで失敗しても、取得できた分は使う
			}
			return nil, err
		}
		out = append(out, items...)
		if len(items) < rakutenHitsPerPage {
			break // 最終ページ
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *Rakuten) fetchPage(ctx context.Context, client *http.Client, query string, page int) ([]Candidate, error) {
	params := url.Values{}
	params.Set("applicationId", r.ApplicationID)
	params.Set("accessKey", r.AccessKey)
	params.Set("keyword", query)
	params.Set("format", "json")
	params.Set("formatVersion", "2")
	params.Set("hits", strconv.Itoa(rakutenHitsPerPage))
	params.Set("page", strconv.Itoa(page))
	params.Set("imageFlag", "1") // 画像のある商品だけ(画像照合に使うため)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.Endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if r.Referer != "" {
		req.Header.Set("Referer", r.Referer)
		if u, err := url.Parse(r.Referer); err == nil && u.Scheme != "" && u.Host != "" {
			req.Header.Set("Origin", u.Scheme+"://"+u.Host)
		}
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rakuten: request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("rakuten: read failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		// 認証情報は含まれないが、本文が長い場合があるため先頭だけログ用に残す
		return nil, fmt.Errorf("rakuten: status %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	return parseRakutenItems(body)
}

// parseRakutenItems は応答を解釈する。formatVersion=2(Items[].itemName)を想定するが、
// 旧形式(Items[].Item.itemName)や画像URLが {"imageUrl": ...} の形でも読めるようにしておく。
func parseRakutenItems(body []byte) ([]Candidate, error) {
	var root struct {
		Items []json.RawMessage `json:"Items"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("rakuten: unparsable response: %w", err)
	}
	type rawItem struct {
		ItemName        string            `json:"itemName"`
		ItemPrice       json.Number       `json:"itemPrice"`
		ItemURL         string            `json:"itemUrl"`
		MediumImageUrls []json.RawMessage `json:"mediumImageUrls"`
	}
	out := make([]Candidate, 0, len(root.Items))
	for _, raw := range root.Items {
		var it rawItem
		if err := json.Unmarshal(raw, &it); err != nil {
			continue
		}
		if it.ItemName == "" {
			var wrapped struct {
				Item rawItem `json:"Item"`
			}
			if err := json.Unmarshal(raw, &wrapped); err != nil {
				continue
			}
			it = wrapped.Item
		}
		price, err := it.ItemPrice.Int64()
		if err != nil || !validPrice(int(price)) {
			continue
		}
		imageURL := ""
		for _, m := range it.MediumImageUrls {
			var s string
			if json.Unmarshal(m, &s) == nil && s != "" {
				imageURL = s
				break
			}
			var obj struct {
				ImageURL string `json:"imageUrl"`
			}
			if json.Unmarshal(m, &obj) == nil && obj.ImageURL != "" {
				imageURL = obj.ImageURL
				break
			}
		}
		if imageURL == "" {
			continue
		}
		out = append(out, Candidate{
			Source:   "rakuten",
			Title:    it.ItemName,
			Price:    int(price),
			ImageURL: imageURL,
			ItemURL:  it.ItemURL,
		})
	}
	return out, nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
