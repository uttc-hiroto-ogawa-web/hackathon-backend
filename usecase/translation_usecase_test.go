package usecase

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"hackathon-backend/model"
	"hackathon-backend/translate"
)

// ---- テスト用の偽物 ----

type fakeTrDAO struct {
	rules  []model.TranslationRule
	pages  []string
	manual []model.ManualTranslation
	cache  map[string]string
	nextID uint
}

func newFakeTrDAO() *fakeTrDAO { return &fakeTrDAO{cache: map[string]string{}} }

func (f *fakeTrDAO) ListRules() ([]model.TranslationRule, error) { return f.rules, nil }
func (f *fakeTrDAO) ReplaceRules(r []model.TranslationRule) error {
	f.rules = r
	return nil
}
func (f *fakeTrDAO) ListPages() ([]model.NoAutoTranslatePage, error) {
	var out []model.NoAutoTranslatePage
	for _, p := range f.pages {
		out = append(out, model.NoAutoTranslatePage{Pattern: p})
	}
	return out, nil
}
func (f *fakeTrDAO) ReplacePages(p []string) error { f.pages = p; return nil }
func (f *fakeTrDAO) ListManual(int) ([]model.ManualTranslation, error) {
	return f.manual, nil
}
func (f *fakeTrDAO) CountManual() (int64, error) { return int64(len(f.manual)), nil }
func (f *fakeTrDAO) UpsertManual(m *model.ManualTranslation) error {
	for i, e := range f.manual {
		if e.Scope == m.Scope && e.Lang == m.Lang && e.SourceHash == m.SourceHash {
			f.manual[i].Translated = m.Translated
			return nil
		}
	}
	f.nextID++
	m.ID = f.nextID
	f.manual = append(f.manual, *m)
	return nil
}
func (f *fakeTrDAO) DeleteManual(id uint) (bool, error) {
	for i, e := range f.manual {
		if e.ID == id {
			f.manual = append(f.manual[:i], f.manual[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeTrDAO) FindManual(lang string, hashes []string) ([]model.ManualTranslation, error) {
	var out []model.ManualTranslation
	for _, e := range f.manual {
		for _, h := range hashes {
			if e.Lang == lang && e.SourceHash == h {
				out = append(out, e)
			}
		}
	}
	return out, nil
}
func (f *fakeTrDAO) GetCache(hashes []string) (map[string]string, error) {
	out := map[string]string{}
	for _, h := range hashes {
		if v, ok := f.cache[h]; ok {
			out[h] = v
		}
	}
	return out, nil
}
func (f *fakeTrDAO) PutCache(rows []model.TranslationCache) error {
	for _, r := range rows {
		f.cache[r.Hash] = r.Text
	}
	return nil
}
func (f *fakeTrDAO) DeleteCacheOtherThan(int64) error { f.cache = map[string]string{}; return nil }
func (f *fakeTrDAO) CountCache() (int64, error)       { return int64(len(f.cache)), nil }

type fakeSettings struct{ m map[string]string }

func (f *fakeSettings) Get(k string) (string, bool, error) { v, ok := f.m[k]; return v, ok, nil }
func (f *fakeSettings) Set(k, v string, _ uint) error      { f.m[k] = v; return nil }

type countingBackend struct {
	calls int
	err   error
}

func (c *countingBackend) Translate(_ context.Context, p translate.TranslateParams) ([]string, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	out := make([]string, len(p.Texts))
	for i, t := range p.Texts {
		out[i] = "[" + p.Lang + "]" + t
	}
	return out, nil
}

type noopGlossary struct{ synced int }

func (n *noopGlossary) CreateGlossary(context.Context, string, map[string]string) (string, error) {
	n.synced++
	return "g1", nil
}
func (n *noopGlossary) PutDictionary(context.Context, string, string, string) error {
	n.synced++
	return nil
}
func (n *noopGlossary) DeleteDictionary(context.Context, string, string) error { return nil }
func (n *noopGlossary) DeleteGlossary(context.Context, string) error           { return nil }
func (n *noopGlossary) CreateStyleRule(context.Context, string, string, []translate.Instruction) (string, error) {
	return "s1", nil
}
func (n *noopGlossary) DeleteStyleRule(context.Context, string) error { return nil }

func newSvc(b translate.Backend) (*TranslationService, *fakeTrDAO, *noopGlossary) {
	d := newFakeTrDAO()
	g := &noopGlossary{}
	var gl translate.GlossaryAPI
	if b != nil {
		gl = g
	}
	svc := NewTranslationService(d, &fakeSettings{m: map[string]string{}}, b, gl,
		TranslationOptions{UserLimit: 1000, AnonLimit: 100, GlobalLimit: 5000})
	if err := svc.Load(); err != nil {
		panic(err)
	}
	return svc, d, g
}

func ctx() context.Context { return context.Background() }

func isValidation(err error, field string) bool {
	var ve *ValidationError
	return errors.As(err, &ve) && strings.HasPrefix(ve.Field, field)
}

// ---- ルールの検証 ----

func TestValidateRules(t *testing.T) {
	cases := []struct {
		name  string
		in    []RuleInput
		field string
	}{
		{"種類が不正", []RuleInput{{Kind: "x", Lang: "en", Source: "a", Target: "b"}}, "rules[0].kind"},
		{"用語の翻訳先に日本語", []RuleInput{{Kind: "term", Lang: "ja", Source: "a", Target: "b"}}, "rules[0].lang"},
		{"用語の訳が空", []RuleInput{{Kind: "term", Lang: "en", Source: "出品", Target: " "}}, "rules[0].target"},
		{"改行つき", []RuleInput{{Kind: "term", Lang: "en", Source: "出\n品", Target: "b"}}, "rules[0].source"},
		{"タブつき", []RuleInput{{Kind: "term", Lang: "en", Source: "a", Target: "b\tc"}}, "rules[0].target"},
		{"見えない文字", []RuleInput{{Kind: "keep", Source: "a​b"}}, "rules[0].source"},
		{"非表示語が短い", []RuleInput{{Kind: "hidden", Lang: "ja", Source: "あ"}}, "rules[0].source"},
		{"非表示語の言語が不正", []RuleInput{{Kind: "hidden", Lang: "fr", Source: "ab"}}, "rules[0].lang"},
		{"重複", []RuleInput{{Kind: "keep", Source: "メルカリ"}, {Kind: "keep", Source: "メルカリ"}}, "rules[1].source"},
		{"非表示語の表記ゆれの重複", []RuleInput{{Kind: "hidden", Lang: "ja", Source: "ばか"}, {Kind: "hidden", Lang: "ja", Source: "バカ"}}, "rules[1].source"},
		{"翻訳しない語と用語の両立", []RuleInput{{Kind: "keep", Source: "出品"}, {Kind: "term", Lang: "en", Source: "出品", Target: "listing"}}, "rules"},
		{"長すぎる指示", []RuleInput{{Kind: "instruction", Lang: "en", Source: "x", Target: strings.Repeat("あ", 301)}}, "rules[0].target"},
	}
	for _, c := range cases {
		if _, err := validateRules(c.in); !isValidation(err, c.field) {
			t.Errorf("%s: err=%v want field %s", c.name, err, c.field)
		}
	}
	ok, err := validateRules([]RuleInput{
		{Kind: "term", Lang: "en", Source: " 出品 ", Target: " listing "},
		{Kind: "term", Lang: "ko", Source: "出品", Target: "등록"},
		{Kind: "keep", Lang: "en", Source: "メルカリ"}, // keepの言語は常に「*」になる
		{Kind: "hidden", Lang: "ja", Source: "禁止語"},
		{Kind: "instruction", Lang: "en", Source: "丁寧", Target: "Use polite tone"},
	})
	if err != nil || len(ok) != 5 || ok[0].Source != "出品" || ok[0].Target != "listing" || ok[2].Lang != "*" {
		t.Fatalf("%+v %v", ok, err)
	}
}

func TestPagesValidation(t *testing.T) {
	svc, d, _ := newSvc(&countingBackend{})
	if _, err := svc.ReplacePages(1, []string{"/terms", "terms"}); !isValidation(err, "pages[1]") {
		t.Fatal(err)
	}
	if _, err := svc.ReplacePages(1, []string{"/a", "/a"}); !isValidation(err, "pages[1]") {
		t.Fatal(err)
	}
	if _, err := svc.ReplacePages(1, []string{"/terms/*", "/privacy"}); err != nil || len(d.pages) != 2 {
		t.Fatal(err, d.pages)
	}
}

// ---- 翻訳 ----

func TestTranslateCachesUIInDBAndUserInMemory(t *testing.T) {
	b := &countingBackend{}
	svc, d, _ := newSvc(b)
	items := []TranslateItem{{Text: "商品一覧", Kind: "ui"}, {Text: "これは本物のコートです", Kind: "user"}}
	r, err := svc.Translate(ctx(), "u:1", true, "en", "/", items)
	if err != nil || r.Results[0].Text != "[en]商品一覧" || r.Results[0].Source != translate.SourceDeepL {
		t.Fatalf("%+v %v", r, err)
	}
	if len(d.cache) != 1 {
		t.Fatalf("画面の文言だけをDBに保存する: %d", len(d.cache))
	}
	calls := b.calls
	r, _ = svc.Translate(ctx(), "u:1", true, "en", "/", items)
	if b.calls != calls || r.Results[0].Source != translate.SourceCache || r.Results[1].Source != translate.SourceCache {
		t.Fatalf("2回目はDeepLを呼ばない: calls=%d %+v", b.calls, r)
	}
	// 別の言語は別の結果
	r, _ = svc.Translate(ctx(), "u:1", true, "ko", "/", items[:1])
	if r.Results[0].Text != "[ko]商品一覧" {
		t.Fatal(r.Results[0])
	}
}

func TestRulesChangeInvalidatesCache(t *testing.T) {
	b := &countingBackend{}
	svc, d, _ := newSvc(b)
	items := []TranslateItem{{Text: "商品一覧", Kind: "ui"}}
	_, _ = svc.Translate(ctx(), "u:1", true, "en", "/", items)
	if len(d.cache) != 1 {
		t.Fatal("not cached")
	}
	if _, err := svc.ReplaceRules(ctx(), 9, []RuleInput{{Kind: "term", Lang: "en", Source: "商品", Target: "item"}}); err != nil {
		t.Fatal(err)
	}
	if len(d.cache) != 0 {
		t.Fatal("ルール変更で保存済みの翻訳は消える")
	}
	before := b.calls
	_, _ = svc.Translate(ctx(), "u:1", true, "en", "/", items)
	if b.calls != before+1 {
		t.Fatal("ルール変更後は翻訳し直す")
	}
}

func TestHiddenWordInJapaneseAndTranslated(t *testing.T) {
	b := &countingBackend{}
	svc, _, _ := newSvc(b)
	if _, err := svc.ReplaceRules(ctx(), 1, []RuleInput{{Kind: "hidden", Lang: "ja", Source: "禁止語"}}); err != nil {
		t.Fatal(err)
	}
	r, _ := svc.Translate(ctx(), "u:1", true, "ja", "/", []TranslateItem{{Text: "これは禁止語です", Kind: "user"}})
	if r.Results[0].Text != "これは**です" || b.calls != 0 {
		t.Fatalf("%+v calls=%d", r, b.calls)
	}
	r, _ = svc.Translate(ctx(), "u:1", true, "en", "/", []TranslateItem{{Text: "これは禁止語です", Kind: "user"}})
	if strings.Contains(r.Results[0].Text, "禁止語") {
		t.Fatalf("翻訳でも非表示語が出ている: %q", r.Results[0].Text)
	}
}

func TestNoAutoPageUsesManualOnly(t *testing.T) {
	b := &countingBackend{}
	svc, _, _ := newSvc(b)
	if _, err := svc.ReplacePages(1, []string{"/terms/*"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpsertManual(1, ManualInput{Scope: "/terms/*", Lang: "en", SourceText: " 第1条 ", Translated: "Article 1"}); err != nil {
		t.Fatal(err)
	}
	items := []TranslateItem{{Text: "第1条", Kind: "ui"}, {Text: "第2条", Kind: "ui"}}
	r, err := svc.Translate(ctx(), "u:1", true, "en", "/terms/privacy", items)
	if err != nil || b.calls != 0 {
		t.Fatalf("禁止ページでDeepLを呼んではいけない: calls=%d err=%v", b.calls, err)
	}
	if r.Results[0].Text != "Article 1" || r.Results[0].Source != translate.SourceManual ||
		r.Results[1].Text != "第2条" || r.Results[1].Source != translate.SourceOriginal || r.Reason != ReasonNoAutoDoc {
		t.Fatalf("%+v", r)
	}
	// 他のページでは通常どおり自動翻訳
	r, _ = svc.Translate(ctx(), "u:1", true, "en", "/products", items[:1])
	if r.Results[0].Source != translate.SourceDeepL || b.calls != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestManualScopeSpecificBeatsWildcard(t *testing.T) {
	svc, _, _ := newSvc(&countingBackend{})
	_, _ = svc.ReplacePages(1, []string{"/terms"})
	_, _ = svc.UpsertManual(1, ManualInput{Scope: "*", Lang: "en", SourceText: "同意する", Translated: "Agree (common)"})
	_, _ = svc.UpsertManual(1, ManualInput{Scope: "/terms", Lang: "en", SourceText: "同意する", Translated: "I agree"})
	r, _ := svc.Translate(ctx(), "u:1", true, "en", "/terms", []TranslateItem{{Text: "同意する", Kind: "ui"}})
	if r.Results[0].Text != "I agree" {
		t.Fatalf("%+v", r)
	}
}

func TestManualValidationAndDelete(t *testing.T) {
	svc, _, _ := newSvc(&countingBackend{})
	bad := []ManualInput{
		{Scope: "terms", Lang: "en", SourceText: "a", Translated: "b"},
		{Scope: "/terms", Lang: "ja", SourceText: "a", Translated: "b"},
		{Scope: "/terms", Lang: "en", SourceText: "", Translated: "b"},
		{Scope: "/terms", Lang: "en", SourceText: "a", Translated: " "},
		{Scope: "/terms", Lang: "en", SourceText: strings.Repeat("あ", translate.MaxManualRunes+1), Translated: "b"},
	}
	for i, in := range bad {
		if _, err := svc.UpsertManual(1, in); !isValidation(err, "") {
			t.Errorf("%d: %v", i, err)
		}
	}
	ov, err := svc.UpsertManual(1, ManualInput{Scope: "", Lang: "ko", SourceText: "a", Translated: "b"})
	if err != nil || len(ov.Manual) != 1 || ov.Manual[0].Scope != "*" {
		t.Fatalf("%+v %v", ov, err)
	}
	if _, err := svc.DeleteManual(999); !errors.Is(err, ErrTranslationNotFound) {
		t.Fatal(err)
	}
	if ov, err := svc.DeleteManual(ov.Manual[0].ID); err != nil || len(ov.Manual) != 0 {
		t.Fatal(err)
	}
}

func TestTranslateInputValidation(t *testing.T) {
	svc, _, _ := newSvc(&countingBackend{})
	ok := []TranslateItem{{Text: "a", Kind: "ui"}}
	if _, err := svc.Translate(ctx(), "u:1", true, "fr", "/", ok); !isValidation(err, "lang") {
		t.Fatal(err)
	}
	if _, err := svc.Translate(ctx(), "u:1", true, "en", "/", nil); !isValidation(err, "items") {
		t.Fatal(err)
	}
	if _, err := svc.Translate(ctx(), "u:1", true, "en", "/", []TranslateItem{{Text: "a", Kind: "x"}}); !isValidation(err, "items") {
		t.Fatal(err)
	}
	if _, err := svc.Translate(ctx(), "u:1", true, "en", "/", []TranslateItem{{Text: strings.Repeat("あ", MaxTranslateTextRunes+1), Kind: "user"}}); !isValidation(err, "items") {
		t.Fatal(err)
	}
	many := make([]TranslateItem, MaxTranslateItems+1)
	for i := range many {
		many[i] = TranslateItem{Text: "a" + strconv.Itoa(i), Kind: "ui"}
	}
	if _, err := svc.Translate(ctx(), "u:1", true, "en", "/", many); !isValidation(err, "items") {
		t.Fatal(err)
	}
}

func TestDeepLFailureReturnsOriginal(t *testing.T) {
	b := &countingBackend{err: &translate.APIError{Status: 456}}
	svc, d, _ := newSvc(b)
	items := []TranslateItem{{Text: "商品一覧", Kind: "ui"}}
	r, err := svc.Translate(ctx(), "u:1", true, "en", "/", items)
	if err != nil || r.Reason != ReasonBusy || r.Results[0].Text != "商品一覧" || len(d.cache) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	// 上限(456)の後は、しばらくDeepLを呼ばない
	calls := b.calls
	r, _ = svc.Translate(ctx(), "u:1", true, "en", "/", items)
	if b.calls != calls || r.Reason != ReasonBusy {
		t.Fatalf("calls %d→%d", calls, b.calls)
	}
}

func TestDailyLimits(t *testing.T) {
	b := &countingBackend{}
	svc, _, _ := newSvc(b) // 未ログインは1日100文字
	long := strings.Repeat("あ", 60)
	r, _ := svc.Translate(ctx(), "ip:1", false, "en", "/", []TranslateItem{{Text: long, Kind: "user"}})
	if r.Reason != "" {
		t.Fatal(r.Reason)
	}
	r, _ = svc.Translate(ctx(), "ip:1", false, "en", "/", []TranslateItem{{Text: long + "い", Kind: "user"}})
	if r.Reason != ReasonLimit || r.Results[0].Source != translate.SourceOriginal {
		t.Fatalf("%+v", r)
	}
	// 別の利用者は影響を受けない
	r, _ = svc.Translate(ctx(), "ip:2", false, "en", "/", []TranslateItem{{Text: long, Kind: "user"}})
	if r.Reason != "" {
		t.Fatal(r.Reason)
	}
}

func TestDisabledWithoutBackend(t *testing.T) {
	svc, _, _ := newSvc(nil)
	if cfg := svc.Config(); cfg.Enabled {
		t.Fatal("enabled")
	}
	r, err := svc.Translate(ctx(), "u:1", true, "en", "/", []TranslateItem{{Text: "商品一覧", Kind: "ui"}})
	if err != nil || r.Reason != ReasonDisabled || r.Results[0].Text != "商品一覧" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestReplaceRulesSyncsGlossary(t *testing.T) {
	svc, _, g := newSvc(&countingBackend{})
	ov, err := svc.ReplaceRules(ctx(), 1, []RuleInput{{Kind: "term", Lang: "en", Source: "出品", Target: "listing"}})
	if err != nil || g.synced == 0 || !ov.Sync.OK || ov.Sync.Terms["en"] != 1 {
		t.Fatalf("%+v %v synced=%d", ov.Sync, err, g.synced)
	}
	if gid, _ := svc.current().state.Resources("en"); gid != "g1" {
		t.Fatal("用語集のIDが翻訳に使われない")
	}
}
