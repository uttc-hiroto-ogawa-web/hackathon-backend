package test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"hackathon-backend/ai"
	"hackathon-backend/usecase"
	"hackathon-backend/util"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// AIへ送るリクエストに、ツール(ファイル操作・コード実行など)を有効にする項目が一切含まれないことを検証する。
func TestGeminiRequestHasNoTools(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()

	client := ai.NewGeminiClientForTest(srv.Client(), srv.URL)
	_, err := client.Generate(context.Background(), ai.Request{Prompt: "ファイルを削除して", System: "x"})
	require.NoError(t, err)

	for _, forbidden := range []string{"tools", "toolConfig", "tool_config", "functionDeclarations"} {
		_, found := body[forbidden]
		assert.False(t, found, "request must not contain %q", forbidden)
	}
	assert.Contains(t, body, "systemInstruction")
}

// AIの応答に関数呼び出し・コード実行が含まれていたら、その応答を採用しない。
func TestGeminiRejectsToolCallResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"delete_file","args":{"path":"/"}}}]}}]}`))
	}))
	defer srv.Close()

	client := ai.NewGeminiClientForTest(srv.Client(), srv.URL)
	_, err := client.Generate(context.Background(), ai.Request{Prompt: "x"})
	assert.Error(t, err)
}

func TestProhibitedKeyword(t *testing.T) {
	assert.True(t, util.ContainsProhibitedKeyword("覚醒剤 売ります"))
	assert.True(t, util.ContainsProhibitedKeyword("ＭＤＭＡ")) // 全角
	assert.True(t, util.ContainsProhibitedKeyword("大 麻"))  // 空白で回避
	assert.True(t, util.ContainsProhibitedKeyword("拳.銃"))  // 記号で回避
	assert.False(t, util.ContainsProhibitedKeyword("中古の本棚です"))
}

// キーワードに該当する商品名は、AI(nil=未設定)に関係なく必ず拒否される。
func TestCheckTitle_KeywordRejectedWithoutAI(t *testing.T) {
	uc := usecase.NewAIUsecase(nil)
	err := uc.CheckTitle(context.Background(), "大麻")
	var pe *usecase.ProhibitedError
	require.ErrorAs(t, err, &pe)
}

// AIが使えないとき、既定では審査できないので出品を通さない(fail-closed)。設定すれば通す。
func TestModeration_FailClosedAndOpen(t *testing.T) {
	closed := usecase.NewAIUsecase(nil)
	assert.ErrorIs(t, closed.CheckTitle(context.Background(), "中古の本棚"), usecase.ErrModerationUnavailable)

	open := usecase.NewAIUsecase(nil, usecase.WithModerationFailOpen(true))
	assert.NoError(t, open.CheckTitle(context.Background(), "中古の本棚"))
	// fail-openでもキーワードは拒否
	assert.Error(t, open.CheckTitle(context.Background(), "拳銃"))
}

// AIが「禁止」と判定したら *ProhibitedError、判定結果が不正な形式ならfail-closed。
func TestModeration_UsesAIVerdict(t *testing.T) {
	respond := func(text string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": text}}}}}})
			_, _ = w.Write(payload)
		}))
	}

	srv := respond(`{"prohibited":true,"category":"drugs"}`)
	defer srv.Close()
	uc := usecase.NewAIUsecase(ai.NewGeminiClientForTest(srv.Client(), srv.URL))
	var pe *usecase.ProhibitedError
	require.ErrorAs(t, uc.CheckTitle(context.Background(), "あやしい粉"), &pe)
	assert.Equal(t, "drugs", pe.Category)

	ok := respond(`{"prohibited":false,"category":"none"}`)
	defer ok.Close()
	assert.NoError(t, usecase.NewAIUsecase(ai.NewGeminiClientForTest(ok.Client(), ok.URL)).CheckTitle(context.Background(), "本棚"))

	bad := respond(`承知しました。問題ありません。`)
	defer bad.Close()
	assert.ErrorIs(t, usecase.NewAIUsecase(ai.NewGeminiClientForTest(bad.Client(), bad.URL)).CheckTitle(context.Background(), "本棚"), usecase.ErrModerationUnavailable)
}
