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
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
)

// cloudPlatformScope はVertex AI (aiplatform.googleapis.com) 呼び出しに必要なOAuthスコープ。
const cloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"

// GeminiClient はGemini Enterprise Agent Platform(Vertex AI)へのアクセスを提供する。
type GeminiClient struct {
	projectID  string
	location   string
	model      string
	httpClient *http.Client
}

// NewGeminiClient はADCを用いて認証済みのhttp.Clientを作成し、GeminiClientを返す。
// ADCの解決(認証情報ファイルの探索や環境判定)はネットワーク・ファイルI/Oを伴うため、
// アプリ起動時に一度だけ呼び出す想定(呼び出し側=main.go)。
func NewGeminiClient(ctx context.Context, projectID, location, model string) (*GeminiClient, error) {
	if projectID == "" {
		return nil, fmt.Errorf("gemini: GCP project ID is required (set GEMINI_PROJECT_ID)")
	}
	if location == "" {
		location = "us-central1"
	}
	if model == "" {
		model = "gemini-2.5-flash-lite"
	}

	httpClient, err := google.DefaultClient(ctx, cloudPlatformScope)
	if err != nil {
		return nil, fmt.Errorf("gemini: failed to build ADC-authenticated client: %w", err)
	}
	httpClient.Timeout = 30 * time.Second

	return &GeminiClient{
		projectID:  projectID,
		location:   location,
		model:      model,
		httpClient: httpClient,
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

type generationConfig struct {
	Temperature     float64 `json:"temperature,omitempty"`
	MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
}

type generateContentResponse struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

// GenerateText はテキストのみのプロンプトを送信し、生成結果の文字列を返す。
// 商品説明の自動生成、質問応答、コンテンツモデレーションの判定などに利用する。
func (c *GeminiClient) GenerateText(ctx context.Context, prompt string) (string, error) {
	reqBody := generateContentRequest{
		Contents: []geminiContent{
			{Role: "user", Parts: []geminiPart{{Text: prompt}}},
		},
		GenerationConfig: &generationConfig{Temperature: 0.4, MaxOutputTokens: 1024},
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
		GenerationConfig: &generationConfig{Temperature: 0.2, MaxOutputTokens: 1024},
	}
	return c.send(ctx, reqBody)
}

// send はVertex AI(Gemini Enterprise Agent Platform)のgenerateContentエンドポイントへPOSTする。
// 認証はhttpClientに組み込まれたADCトークンソースが自動的にAuthorizationヘッダを付与するため、
// APIキーをURLやヘッダに含める必要はない。
func (c *GeminiClient) send(ctx context.Context, reqBody generateContentRequest) (string, error) {
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("gemini: failed to marshal request: %w", err)
	}

	url := fmt.Sprintf(
		"https://%s-aiplatform.googleapis.com/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
		c.location, c.projectID, c.location, c.model,
	)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("gemini: failed to build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("gemini: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("gemini: failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini: API returned status %d: %s", resp.StatusCode, string(body))
	}

	var parsed generateContentResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("gemini: failed to parse response: %w", err)
	}

	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini: empty response from model")
	}

	// 複数パートに分かれて返る場合があるため、テキストを連結する。
	var sb strings.Builder
	for _, part := range parsed.Candidates[0].Content.Parts {
		sb.WriteString(part.Text)
	}
	return strings.TrimSpace(sb.String()), nil
}
