package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// APIError はDeepL APIが返したエラー。
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("deepl api error: status=%d %s", e.Status, e.Message)
}

// IsQuota は、利用量の上限(456)に達したことか。
func (e *APIError) IsQuota() bool { return e.Status == 456 }

// TranslateParams は1回の翻訳呼び出しの指定。
type TranslateParams struct {
	Texts      []string // タグつき(XML)の原文
	Lang       string   // サイトの言語コード(en/zh/ko)
	GlossaryID string   // 空なら用語集を使わない
	StyleID    string   // 空ならカスタムルールを使わない
}

// Backend は翻訳の呼び出し先(本番はDeepL、テストでは差し替える)。
type Backend interface {
	Translate(ctx context.Context, p TranslateParams) ([]string, error)
}

// Client はDeepL APIのクライアント。
type Client struct {
	baseURL string
	key     string
	http    *http.Client
}

// NewClient はクライアントを作る。baseURL が空なら、キーの末尾が「:fx」なら無料プラン用、そうでなければ有料プラン用のURLを使う。
func NewClient(apiKey, baseURL string) *Client {
	if baseURL == "" {
		if strings.HasSuffix(apiKey, ":fx") {
			baseURL = "https://api-free.deepl.com"
		} else {
			baseURL = "https://api.deepl.com"
		}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), key: apiKey, http: &http.Client{Timeout: 20 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return &APIError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Translate はDeepLで翻訳する(原文は日本語固定。用語集は原文の言語の指定が必須のため、自動判定はしない)。
func (c *Client) Translate(ctx context.Context, p TranslateParams) ([]string, error) {
	lang, ok := Lookup(p.Lang)
	if !ok || lang.DeepLTarget == "" {
		return nil, fmt.Errorf("unsupported target language %q", p.Lang)
	}
	body := map[string]any{
		"text":         p.Texts,
		"source_lang":  "JA",
		"target_lang":  lang.DeepLTarget,
		"tag_handling": "xml",
		"ignore_tags":  []string{tagKeep, tagVar},
	}
	if p.GlossaryID != "" {
		body["glossary_id"] = p.GlossaryID
	}
	if p.StyleID != "" {
		body["style_id"] = p.StyleID
	}
	var out struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := c.do(ctx, http.MethodPost, "/v2/translate", body, &out); err != nil {
		return nil, err
	}
	if len(out.Translations) != len(p.Texts) {
		return nil, errors.New("deepl returned an unexpected number of translations")
	}
	res := make([]string, len(out.Translations))
	for i, t := range out.Translations {
		res[i] = t.Text
	}
	return res, nil
}

// ---- 用語集(v3: 1つの用語集に、言語の組ごとの辞書を持たせる) ----

type dictionaryBody struct {
	SourceLang    string `json:"source_lang"`
	TargetLang    string `json:"target_lang"`
	Entries       string `json:"entries"`
	EntriesFormat string `json:"entries_format"`
}

// CreateGlossary は用語集を作り、IDを返す。dicts は 言語コード → TSV(原語<TAB>訳 を改行で区切る)。
func (c *Client) CreateGlossary(ctx context.Context, name string, dicts map[string]string) (string, error) {
	var ds []dictionaryBody
	for lang, entries := range dicts {
		l, ok := Lookup(lang)
		if !ok || l.DeepLGlossary == "" {
			continue
		}
		ds = append(ds, dictionaryBody{SourceLang: "ja", TargetLang: l.DeepLGlossary, Entries: entries, EntriesFormat: "tsv"})
	}
	var out struct {
		GlossaryID string `json:"glossary_id"`
	}
	if err := c.do(ctx, http.MethodPost, "/v3/glossaries", map[string]any{"name": name, "dictionaries": ds}, &out); err != nil {
		return "", err
	}
	if out.GlossaryID == "" {
		return "", errors.New("deepl returned no glossary id")
	}
	return out.GlossaryID, nil
}

// PutDictionary は、用語集の1つの言語の辞書を、まるごと置き換える(無ければ作る)。
func (c *Client) PutDictionary(ctx context.Context, glossaryID, lang, entries string) error {
	l, ok := Lookup(lang)
	if !ok || l.DeepLGlossary == "" {
		return fmt.Errorf("unsupported language %q", lang)
	}
	return c.do(ctx, http.MethodPut, "/v3/glossaries/"+url.PathEscape(glossaryID)+"/dictionaries",
		dictionaryBody{SourceLang: "ja", TargetLang: l.DeepLGlossary, Entries: entries, EntriesFormat: "tsv"}, nil)
}

// DeleteDictionary は用語集の1つの言語の辞書を消す。
func (c *Client) DeleteDictionary(ctx context.Context, glossaryID, lang string) error {
	l, ok := Lookup(lang)
	if !ok || l.DeepLGlossary == "" {
		return fmt.Errorf("unsupported language %q", lang)
	}
	q := url.Values{"source_lang": {"ja"}, "target_lang": {l.DeepLGlossary}}
	return c.do(ctx, http.MethodDelete, "/v3/glossaries/"+url.PathEscape(glossaryID)+"/dictionaries?"+q.Encode(), nil, nil)
}

// DeleteGlossary は用語集を消す。
func (c *Client) DeleteGlossary(ctx context.Context, glossaryID string) error {
	return c.do(ctx, http.MethodDelete, "/v3/glossaries/"+url.PathEscape(glossaryID), nil, nil)
}

// ---- スタイルルール(カスタムルール。有料プランのみ) ----

// Instruction はカスタムルール1件。
type Instruction struct{ Label, Prompt string }

// CreateStyleRule は、言語 lang のスタイルルールを作り、IDを返す。
func (c *Client) CreateStyleRule(ctx context.Context, lang, name string, ins []Instruction) (string, error) {
	l, ok := Lookup(lang)
	if !ok || l.DeepLGlossary == "" {
		return "", fmt.Errorf("unsupported language %q", lang)
	}
	type ci struct {
		Label          string `json:"label"`
		Prompt         string `json:"prompt"`
		SourceLanguage string `json:"source_language"`
	}
	cis := make([]ci, 0, len(ins))
	for _, i := range ins {
		cis = append(cis, ci{Label: i.Label, Prompt: i.Prompt, SourceLanguage: "ja"})
	}
	var out struct {
		StyleID string `json:"style_id"`
	}
	if err := c.do(ctx, http.MethodPost, "/v3/style_rules",
		map[string]any{"name": name, "language": l.DeepLGlossary, "custom_instructions": cis}, &out); err != nil {
		return "", err
	}
	if out.StyleID == "" {
		return "", errors.New("deepl returned no style id")
	}
	return out.StyleID, nil
}

// DeleteStyleRule はスタイルルールを消す。
func (c *Client) DeleteStyleRule(ctx context.Context, styleID string) error {
	return c.do(ctx, http.MethodDelete, "/v3/style_rules/"+url.PathEscape(styleID), nil, nil)
}
