package test

import (
	"strings"
	"testing"
	"time"

	"hackathon-backend/audit"
	"hackathon-backend/mailer"
	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- 検索条件(操作ログ・利用履歴) ----

func TestParseActivitySearch_KeywordOnlyAndCategoryOnly(t *testing.T) {
	s, err := usecase.ParseActivitySearch(usecase.RawActivitySearch{Keyword: "購入 テスト"}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"購入", "テスト"}, s.Keywords)
	assert.Empty(t, s.Categories)
	assert.Equal(t, "time", s.Sort)
	assert.Equal(t, "desc", s.Order) // 既定は新しい順

	s, err = usecase.ParseActivitySearch(usecase.RawActivitySearch{Category: "purchase,message"}, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"purchase", "message"}, s.Categories)
	assert.Empty(t, s.Keywords)
}

func TestParseActivitySearch_RejectsBadInput(t *testing.T) {
	cases := []usecase.RawActivitySearch{
		{Category: "nope"},
		{Sort: "password"},
		{Order: "sideways"},
		{From: "yesterday"},
		{From: "2026-11-02T10:00", To: "2026-11-01T10:00"},
		{Keyword: strings.Repeat("あ", 51)},
		{Keyword: "a\x00b"},
	}
	for _, raw := range cases {
		_, err := usecase.ParseActivitySearch(raw, false)
		assert.Error(t, err, "%+v", raw)
	}
}

func TestParseActivitySearch_UserScopedIgnoresUsernameAndUserSort(t *testing.T) {
	s, err := usecase.ParseActivitySearch(usecase.RawActivitySearch{Username: "taro", Sort: "user"}, true)
	require.NoError(t, err)
	assert.Empty(t, s.Username)
	assert.Equal(t, "time", s.Sort)
}

func TestParseActivitySearch_Dates(t *testing.T) {
	s, err := usecase.ParseActivitySearch(usecase.RawActivitySearch{From: "2026-11-01T09:00", To: "2026-11-02T09:00"}, false)
	require.NoError(t, err)
	require.NotNil(t, s.From)
	require.NotNil(t, s.To)
	assert.True(t, s.From.Before(*s.To))
	_, off := s.From.Zone()
	assert.Equal(t, 9*60*60, off) // 日本時間
}

func TestParseAdminUserSearch(t *testing.T) {
	s, err := usecase.ParseAdminUserSearch(usecase.RawAdminUserSearch{Status: "active,suspended", Sort: "username", Order: "asc"})
	require.NoError(t, err)
	assert.Equal(t, []string{"active", "suspended"}, s.Statuses)
	assert.Equal(t, "username", s.Sort)
	assert.Equal(t, "asc", s.Order)

	_, err = usecase.ParseAdminUserSearch(usecase.RawAdminUserSearch{Status: "banned"})
	assert.Error(t, err)
	_, err = usecase.ParseAdminUserSearch(usecase.RawAdminUserSearch{Sort: "email; DROP TABLE users"})
	assert.Error(t, err)
}

// ---- 操作の分類 ----

func TestClassify(t *testing.T) {
	c, s := audit.Classify("POST /api/products/:id/purchase")
	assert.Equal(t, model.CategoryPurchase, c)
	assert.NotEmpty(t, s)

	// 表に無い管理画面の操作は、管理操作として扱う
	c, _ = audit.Classify("GET /api/admin/something-new")
	assert.Equal(t, model.CategoryAdmin, c)

	c, s = audit.Classify("GET /unknown")
	assert.Equal(t, model.CategoryOther, c)
	assert.Equal(t, "GET /unknown", s)
	assert.True(t, model.IsValidActivityCategory(c))
}

// ---- メール ----

func TestMailBuild_BlocksHeaderInjection(t *testing.T) {
	cfg := mailer.Config{From: "no-reply@example.com", FromName: "運営"}
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	_, err := mailer.Build(cfg, "a@example.com\r\nBcc: evil@example.com", "件名", "本文", now)
	assert.Error(t, err)
	_, err = mailer.Build(cfg, "a@example.com", "件名\r\nBcc: evil@example.com", "本文", now)
	assert.Error(t, err)
	_, err = mailer.Build(mailer.Config{From: "no-reply@example.com", FromName: "運営\nBcc: x@example.com"}, "a@example.com", "件名", "本文", now)
	assert.Error(t, err)
	_, err = mailer.Build(cfg, "not-an-address", "件名", "本文", now)
	assert.Error(t, err)
	_, err = mailer.Build(cfg, "Name <a@example.com>", "件名", "本文", now)
	assert.Error(t, err) // 表示名つきの宛先は受け付けない
}

func TestMailBuild_BodyIsEncodedAndNotParsedAsHeaders(t *testing.T) {
	cfg := mailer.Config{From: "no-reply@example.com", FromName: "運営"}
	raw, err := mailer.Build(cfg, "a@example.com", "お知らせ", "本文\nBcc: evil@example.com\n", time.Now())
	require.NoError(t, err)
	msg := string(raw)
	assert.Contains(t, msg, "Auto-Submitted: auto-generated")
	assert.Contains(t, msg, "Content-Transfer-Encoding: base64")
	assert.NotContains(t, msg, "Bcc: evil") // 本文はbase64なので、そのままの形では現れない
}

func TestMailConfigEnabled(t *testing.T) {
	assert.False(t, mailer.Config{}.Enabled())
	assert.False(t, mailer.Config{Host: "smtp.example.com"}.Enabled())
	assert.True(t, mailer.Config{Host: "smtp.example.com", From: "no-reply@example.com"}.Enabled())
}
