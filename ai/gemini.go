// Package ai はGoogle Gemini API (Gemini Enterprise Agent Platform / 旧Vertex AI)
// との連携をカプセル化する。usecase層はこのパッケージのインターフェースのみに依存し、
// 具体的なHTTP通信の詳細を知らなくてよいようにする(レイヤードアーキテクチャの原則)。
package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const generativeLanguageBaseURL = "https://generativelanguage.googleapis.com/v1beta/models"

// GeminiClient はGemini APIへのアクセスを提供する。
type GeminiClient struct {
	apiKey     string
	model      string
	httpClient *http.Client
}

func NewGeminiClient(apiKey, model string) *GeminiClient {
	if model == "" {
		model = "gemini-1.5-flash"
	}
	return &GeminiClient{
		apiKey: apiKey,
		model:  model,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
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

func (c *GeminiClient) send(ctx context.Context, reqBody generateContentRequest) (string, error) {
	if c.apiKey == "" {
		return "", fmt.Errorf("gemini: API key is not configured")
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("gemini: failed to marshal request: %w", err)
	}

	url := fmt.Sprintf("%s/%s:generateContent?key=%s", generativeLanguageBaseURL, c.model, c.apiKey)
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

	return parsed.Candidates[0].Content.Parts[0].Text, nil
}
