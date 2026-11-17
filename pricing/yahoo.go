package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// YahooShopping は Yahoo!ショッピング 商品検索API(v3)。appid(Client ID)で認証する。
// APIは1秒に1リクエストまで。
type YahooShopping struct {
	AppID        string
	Endpoint     string // 空なら公式のエンドポイント
	HTTPClient   *http.Client
	PageInterval time.Duration
}

const (
	yahooDefaultEndpoint = "https://shopping.yahooapis.jp/ShoppingWebService/V3/itemSearch"
	yahooPageSize        = 50
)

func (y *YahooShopping) ID() string       { return "yahoo_shopping" }
func (y *YahooShopping) Label() string    { return "Yahoo!ショッピング" }
func (y *YahooShopping) Configured() bool { return y.AppID != "" }

func (y *YahooShopping) Search(ctx context.Context, query string, limit int) ([]Candidate, error) {
	client := y.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	endpoint := y.Endpoint
	if endpoint == "" {
		endpoint = yahooDefaultEndpoint
	}
	interval := y.PageInterval
	if interval == 0 {
		interval = 1100 * time.Millisecond
	}

	var out []Candidate
	for start := 1; len(out) < limit; start += yahooPageSize {
		if start > 1 {
			select {
			case <-ctx.Done():
				return out, ctx.Err()
			case <-time.After(interval):
			}
		}
		items, total, err := y.fetchPage(ctx, client, endpoint, query, start)
		if err != nil {
			if len(out) > 0 {
				return out, nil
			}
			return nil, err
		}
		out = append(out, items...)
		if total < yahooPageSize || start+yahooPageSize > 1000 {
			break
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// fetchPage は1ページ分を取得する。2つ目の戻り値は、そのページに含まれていた商品数(画像や価格で除外する前)。
func (y *YahooShopping) fetchPage(ctx context.Context, client *http.Client, endpoint, query string, start int) ([]Candidate, int, error) {
	params := url.Values{}
	params.Set("appid", y.AppID)
	params.Set("query", query)
	params.Set("results", strconv.Itoa(yahooPageSize))
	params.Set("start", strconv.Itoa(start))
	params.Set("in_stock", "true")
	params.Set("image_size", "146")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("yahoo: request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, 0, fmt.Errorf("yahoo: read failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("yahoo: status %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	return parseYahooItems(body)
}

func parseYahooItems(body []byte) ([]Candidate, int, error) {
	var root struct {
		Hits []struct {
			Name  string      `json:"name"`
			URL   string      `json:"url"`
			Price json.Number `json:"price"`
			Image struct {
				Medium string `json:"medium"`
				Small  string `json:"small"`
			} `json:"image"`
			ExImage struct {
				URL string `json:"url"`
			} `json:"exImage"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, 0, fmt.Errorf("yahoo: unparsable response: %w", err)
	}
	out := make([]Candidate, 0, len(root.Hits))
	for _, h := range root.Hits {
		price, err := h.Price.Int64()
		if err != nil || !validPrice(int(price)) {
			continue
		}
		imageURL := h.ExImage.URL
		if imageURL == "" {
			imageURL = h.Image.Medium
		}
		if imageURL == "" {
			continue
		}
		out = append(out, Candidate{
			Source:   "yahoo_shopping",
			Title:    h.Name,
			Price:    int(price),
			ImageURL: imageURL,
			ItemURL:  h.URL,
		})
	}
	return out, len(root.Hits), nil
}
