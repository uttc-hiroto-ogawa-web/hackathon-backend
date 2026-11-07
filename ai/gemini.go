// Package ai はGoogle Gemini API (Gemini Enterprise Agent Platform / 旧Vertex AI)
// との連携をカプセル化する。usecase層はこのパッケージのインターフェースのみに依存し、
// 具体的なHTTP通信の詳細を知らなくてよいようにする(レイヤードアーキテクチャの原則)。
//
// 認証にはAPIキーではなくApplication Default Credentials (ADC) を用いる。
// ローカル開発では `gcloud auth application-default login`、
// Cloud Run上ではサービスアカウントに紐づく実行環境の認証情報が自動的に使われる。
package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
)

// cloudPlatformScope はVertex AI (aiplatform.googleapis.com) 呼び出しに必要なOAuthスコープ。
const cloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"

// GeminiClient はGemini Enterprise Agent Platform(Vertex AI)へのアクセスを提供する。
type GeminiClient struct {
	projectID     string
	location      string
	model         string
	fallbackModel string // 主モデルが404(提供終了・未提供リージョン)のときに再試行するモデル。空なら再試行しない
	thinkingLevel string // Gemini 3系の思考量(low/medium/high)。空なら指定しない
	httpClient    *http.Client
}

// Options はGeminiClientの任意設定。
type Options struct {
	FallbackModel string
	ThinkingLevel string
}

// DefaultModel / DefaultLocation は環境変数が未設定のときの既定値。
// 旧既定の gemini-2.5-flash-lite 等のGemini 2.5系は Vertex AI で提供終了(2026-10-20)になったため、
// 後継のGemini 3系を使う。モデル名は GEMINI_MODEL で差し替えられる。
const (
	DefaultModel    = "gemini-3.5-flash-lite"
	DefaultLocation = "global"
)

// NewGeminiClient はADCを用いて認証済みのhttp.Clientを作成し、GeminiClientを返す。
// ADCの解決(認証情報ファイルの探索や環境判定)はネットワーク・ファイルI/Oを伴うため、
// アプリ起動時に一度だけ呼び出す想定(呼び出し側=main.go)。
func NewGeminiClient(ctx context.Context, projectID, location, model string, opts Options) (*GeminiClient, error) {
	if projectID == "" {
		return nil, fmt.Errorf("gemini: GCP project ID is required (set GEMINI_PROJECT_ID)")
	}
	if location == "" {
		location = DefaultLocation
	}
	if model == "" {
		model = DefaultModel
	}

	httpClient, err := google.DefaultClient(ctx, cloudPlatformScope)
	if err != nil {
		return nil, fmt.Errorf("gemini: failed to build ADC-authenticated client: %w", err)
	}
	// 思考(thinking)を伴うモデルは応答に時間がかかることがあるため、余裕を持たせる
	httpClient.Timeout = 60 * time.Second

	return &GeminiClient{
		projectID:     projectID,
		location:      location,
		model:         model,
		fallbackModel: strings.TrimSpace(opts.FallbackModel),
		thinkingLevel: strings.ToLower(strings.TrimSpace(opts.ThinkingLevel)),
		httpClient:    httpClient,
	}, nil
}

type geminiPart struct {
	Text       string      `json:"text,omitempty"`
	InlineData *inlineData `json:"inline_data,omitempty"`
}

type inlineData struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"` // base64
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type generateContentRequest struct {
	Contents         []geminiContent   `json:"contents"`
	GenerationConfig *generationConfig `json:"generationConfig,omitempty"`
}

// generationConfig に temperature は含めない。Gemini 3系ではtemperature等のサンプリング指定が
// 非推奨(既定値のままが推奨)で、指定するとエラーや品質低下の原因になるため。
type generationConfig struct {
	MaxOutputTokens int             `json:"maxOutputTokens,omitempty"`
	ThinkingConfig  *thinkingConfig `json:"thinkingConfig,omitempty"`
}

type thinkingConfig struct {
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
}

type generateContentResponse struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
}

// maxOutputTokens は思考トークンも含めた上限。小さいと思考で使い切って本文が空になるため大きめにする。
const maxOutputTokens = 8192

func (c *GeminiClient) newConfig() *generationConfig {
	cfg := &generationConfig{MaxOutputTokens: maxOutputTokens}
	if c.thinkingLevel != "" {
		cfg.ThinkingConfig = &thinkingConfig{ThinkingLevel: c.thinkingLevel}
	}
	return cfg
}

// GenerateText はテキストのみのプロンプトを送信し、生成結果の文字列を返す。
// 商品説明の自動生成、質問応答、コンテンツモデレーションの判定などに利用する。
func (c *GeminiClient) GenerateText(ctx context.Context, prompt string) (string, error) {
	reqBody := generateContentRequest{
		Contents: []geminiContent{
			{Role: "user", Parts: []geminiPart{{Text: prompt}}},
		},
		GenerationConfig: c.newConfig(),
	}
	return c.send(ctx, reqBody)
}

// GenerateFromImageAndText は商品画像とキャプション(テキスト)を渡して、
// その関係性分析や不適切コンテンツ検出などマルチモーダルな解析結果を得るために使う。
// imageBytes は生のバイト列、mimeType は "image/jpeg" 等。
func (c *GeminiClient) GenerateFromImageAndText(ctx context.Context, prompt string, imageBytes []byte, mimeType string) (string, error) {
	encoded := base64.StdEncoding.EncodeToString(imageBytes)
	reqBody := generateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: prompt},
					{InlineData: &inlineData{MimeType: mimeType, Data: encoded}},
				},
			},
		},
		GenerationConfig: c.newConfig(),
	}
	return c.send(ctx, reqBody)
}

// endpoint は指定モデルのgenerateContent URLを返す。
// location が global のときだけ、ホスト名がリージョン接頭辞なしの aiplatform.googleapis.com になる。
func (c *GeminiClient) endpoint(model string) string {
	host := fmt.Sprintf("%s-aiplatform.googleapis.com", c.location)
	if c.location == "global" {
		host = "aiplatform.googleapis.com"
	}
	return fmt.Sprintf(
		"https://%s/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
		host, c.projectID, c.location, model,
	)
}

// send はVertex AI(Gemini Enterprise Agent Platform)のgenerateContentエンドポイントへPOSTする。
// 認証はhttpClientに組み込まれたADCトークンソースが自動的にAuthorizationヘッダを付与するため、
// APIキーをURLやヘッダに含める必要はない。
// 主モデルが404(提供終了など)の場合だけ、設定されていればフォールバックモデルで一度だけ再試行する。
func (c *GeminiClient) send(ctx context.Context, reqBody generateContentRequest) (string, error) {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("gemini: failed to marshal request: %w", err)
	}

	text, status, err := c.post(ctx, c.model, payload)
	if err != nil && status == http.StatusNotFound && c.fallbackModel != "" && c.fallbackModel != c.model {
		log.Printf("[ai] model %q not found (%v); retrying with fallback %q", c.model, err, c.fallbackModel)
		text, _, err = c.post(ctx, c.fallbackModel, payload)
	}
	return text, err
}

func (c *GeminiClient) post(ctx context.Context, model string, payload []byte) (string, int, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(model), bytes.NewReader(payload))
	if err != nil {
		return "", 0, fmt.Errorf("gemini: failed to build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", 0, fmt.Errorf("gemini: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", resp.StatusCode, fmt.Errorf("gemini: failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		// 原因調査用に、モデル名・リージョンとAPIのエラー本文をログに残す(クライアントには返さない)
		return "", resp.StatusCode, fmt.Errorf("gemini: model=%s location=%s API returned status %d: %s",
			model, c.location, resp.StatusCode, truncate(string(body), 1000))
	}

	var parsed generateContentResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", resp.StatusCode, fmt.Errorf("gemini: failed to parse response: %w", err)
	}
	if len(parsed.Candidates) == 0 {
		return "", resp.StatusCode, fmt.Errorf("gemini: no candidates (blockReason=%q)", parsed.PromptFeedback.BlockReason)
	}

	cand := parsed.Candidates[0]
	// 複数パートに分かれて返る場合があるため、テキストを連結する。
	var sb strings.Builder
	for _, part := range cand.Content.Parts {
		sb.WriteString(part.Text)
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", resp.StatusCode, fmt.Errorf("gemini: empty response from model (finishReason=%q)", cand.FinishReason)
	}
	return out, resp.StatusCode, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
