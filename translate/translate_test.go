package translate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeBackend はDeepLの代わり。タグはそのまま残し、本文に「[言語]」を付ける。
type fakeBackend struct {
	calls   [][]string
	mutate  func(src string) string
	failure error
}

func (f *fakeBackend) Translate(_ context.Context, p TranslateParams) ([]string, error) {
	f.calls = append(f.calls, p.Texts)
	if f.failure != nil {
		return nil, f.failure
	}
	out := make([]string, len(p.Texts))
	for i, t := range p.Texts {
		if f.mutate != nil {
			out[i] = f.mutate(t)
		} else {
			out[i] = "[" + p.Lang + "]" + t
		}
	}
	return out, nil
}

func newRules(rules []Rule, pages ...string) *RuleSet { return NewRuleSet(1, rules, pages) }

func TestMaskWords(t *testing.T) {
	rs := newRules([]Rule{
		{Kind: KindHidden, Lang: "ja", Source: "ばか"},
		{Kind: KindHidden, Lang: "en", Source: "ass"},
	})
	cases := []struct{ lang, in, want string }{
		{"ja", "このバカ野郎", "この**野郎"}, // カタカナ・ひらがなの違いを無視
		{"ja", "何もなし", "何もなし"},
		{"en", "You are an ASS", "You are an **"},
		{"en", "a classy pass", "a classy pass"}, // 英単語は境界でだけ一致(class の中には反応しない)
		{"en", "ａｓｓ", "**"},                      // 全角
	}
	for _, c := range cases {
		if got, _ := rs.Mask(c.lang, c.in); got != c.want {
			t.Errorf("Mask(%s,%q)=%q want %q", c.lang, c.in, got, c.want)
		}
	}
}

func TestJapaneseOnlyMasks(t *testing.T) {
	rs := newRules([]Rule{{Kind: KindHidden, Lang: "ja", Source: "禁止語"}})
	b := &fakeBackend{}
	e := &Engine{Backend: b}
	res, err := e.Translate(context.Background(), rs, "ja", []Item{{Text: "これは禁止語です"}})
	if err != nil || res[0].Text != "これは**です" || res[0].Source != SourceOriginal {
		t.Fatalf("got %+v err=%v", res, err)
	}
	if len(b.calls) != 0 {
		t.Fatal("日本語表示でDeepLを呼んではいけない")
	}
}

func TestHiddenWordNeverReachesDeepL(t *testing.T) {
	rs := newRules([]Rule{{Kind: KindHidden, Lang: "ja", Source: "禁止語"}})
	b := &fakeBackend{}
	e := &Engine{Backend: b}
	res, _ := e.Translate(context.Background(), rs, "en", []Item{{Text: "これは禁止語です"}})
	if strings.Contains(b.calls[0][0], "禁止語") || !strings.Contains(b.calls[0][0], "**") {
		t.Fatalf("DeepLへ渡す前に変換されていない: %q", b.calls[0][0])
	}
	if res[0].Source != SourceDeepL {
		t.Fatalf("%+v", res[0])
	}
}

func TestOutputHiddenWordMasked(t *testing.T) {
	rs := newRules([]Rule{{Kind: KindHidden, Lang: "en", Source: "idiot"}})
	b := &fakeBackend{mutate: func(string) string { return "You idiot" }}
	e := &Engine{Backend: b}
	res, _ := e.Translate(context.Background(), rs, "en", []Item{{Text: "あなた"}})
	if res[0].Text != "You **" {
		t.Fatalf("翻訳後の非表示語が変換されていない: %q", res[0].Text)
	}
}

func TestKeepTermProtected(t *testing.T) {
	rs := newRules([]Rule{{Kind: KindKeep, Lang: AllLangs, Source: "メルカリ"}})
	b := &fakeBackend{}
	e := &Engine{Backend: b}
	res, _ := e.Translate(context.Background(), rs, "en", []Item{{Text: "メルカリで買った"}})
	if b.calls[0][0] != "<k>メルカリ</k>で買った" {
		t.Fatalf("src=%q", b.calls[0][0])
	}
	if res[0].Text != "[en]メルカリで買った" {
		t.Fatalf("got %q", res[0].Text)
	}
}

func TestKeepViolationFallsBackToOriginal(t *testing.T) {
	rs := newRules([]Rule{{Kind: KindKeep, Lang: AllLangs, Source: "メルカリ"}})
	b := &fakeBackend{mutate: func(string) string { return "bought on Mercari" }} // タグも語も消えた
	e := &Engine{Backend: b}
	res, err := e.Translate(context.Background(), rs, "en", []Item{{Text: "メルカリで買った"}})
	if err != nil || res[0].Source != SourceOriginal || res[0].Text != "メルカリで買った" {
		t.Fatalf("%+v %v", res[0], err)
	}
}

func TestPlaceholders(t *testing.T) {
	rs := newRules(nil)
	b := &fakeBackend{mutate: func(s string) string { return strings.Replace(s, "件の商品", " items", 1) }}
	e := &Engine{Backend: b}
	res, _ := e.Translate(context.Background(), rs, "en", []Item{{Text: "{p0}件の商品", UI: true}})
	if b.calls[0][0] != "<x>p0</x>件の商品" {
		t.Fatalf("src=%q", b.calls[0][0])
	}
	if res[0].Text != "{p0} items" || res[0].Source != SourceDeepL {
		t.Fatalf("%+v", res[0])
	}
	// 差し込み位置が壊れたら、原文(差し込み位置つき)に戻す
	b2 := &fakeBackend{mutate: func(string) string { return "items" }}
	res, _ = (&Engine{Backend: b2}).Translate(context.Background(), rs, "en", []Item{{Text: "{p0}件の商品", UI: true}})
	if res[0].Text != "{p0}件の商品" || res[0].Source != SourceOriginal {
		t.Fatalf("%+v", res[0])
	}
}

func TestUserTextPlaceholderNotSpecial(t *testing.T) {
	rs := newRules(nil)
	b := &fakeBackend{}
	res, _ := (&Engine{Backend: b}).Translate(context.Background(), rs, "en", []Item{{Text: "{p0} <b>&</b>"}})
	if b.calls[0][0] != "{p0} &lt;b&gt;&amp;&lt;/b&gt;" {
		t.Fatalf("src=%q", b.calls[0][0])
	}
	if res[0].Text != "[en]{p0} <b>&</b>" {
		t.Fatalf("got %q", res[0].Text)
	}
}

func TestInjectedTagsInUserTextCannotForgeKeep(t *testing.T) {
	rs := newRules(nil)
	b := &fakeBackend{}
	res, _ := (&Engine{Backend: b}).Translate(context.Background(), rs, "en", []Item{{Text: "<k>x</k>"}})
	if res[0].Text != "[en]<k>x</k>" {
		t.Fatalf("got %q", res[0].Text)
	}
}

func TestBatching(t *testing.T) {
	rs := newRules(nil)
	b := &fakeBackend{}
	items := make([]Item, 95)
	for i := range items {
		items[i] = Item{Text: fmt.Sprintf("文%d", i)}
	}
	res, err := (&Engine{Backend: b}).Translate(context.Background(), rs, "ko", items)
	if err != nil || len(res) != 95 || len(b.calls) != 3 {
		t.Fatalf("calls=%d err=%v", len(b.calls), err)
	}
	if res[94].Text != "[ko]文94" {
		t.Fatal(res[94].Text)
	}
}

func TestBackendErrorFallsBack(t *testing.T) {
	rs := newRules([]Rule{{Kind: KindHidden, Lang: "ja", Source: "禁止語"}})
	b := &fakeBackend{failure: &APIError{Status: 456, Message: "quota"}}
	res, err := (&Engine{Backend: b}).Translate(context.Background(), rs, "en", []Item{{Text: "禁止語です"}})
	var ae *APIError
	if !errors.As(err, &ae) || !ae.IsQuota() {
		t.Fatalf("err=%v", err)
	}
	if res[0].Text != "**です" || res[0].Source != SourceOriginal {
		t.Fatalf("%+v", res[0])
	}
}

func TestStyleRejectedRetriesWithoutStyle(t *testing.T) {
	rs := newRules(nil)
	n := 0
	b := &styleBackend{n: &n}
	e := &Engine{Backend: b, Resources: func(string) (string, string) { return "g1", "s1" }}
	res, err := e.Translate(context.Background(), rs, "en", []Item{{Text: "こんにちは"}})
	if err != nil || res[0].Source != SourceDeepL || n != 2 || b.lastGlossary != "g1" || b.lastStyle != "" {
		t.Fatalf("res=%+v err=%v n=%d %+v", res, err, n, b)
	}
}

type styleBackend struct {
	n                       *int
	lastGlossary, lastStyle string
}

func (s *styleBackend) Translate(_ context.Context, p TranslateParams) ([]string, error) {
	*s.n++
	s.lastGlossary, s.lastStyle = p.GlossaryID, p.StyleID
	if p.StyleID != "" {
		return nil, &APIError{Status: 400, Message: "bad style"}
	}
	return []string{"Hello"}, nil
}

func TestEmptyTextNotSent(t *testing.T) {
	b := &fakeBackend{}
	res, _ := (&Engine{Backend: b}).Translate(context.Background(), newRules(nil), "en", []Item{{Text: "  "}, {Text: ""}})
	if len(b.calls) != 0 || res[0].Text != "  " {
		t.Fatalf("calls=%d res=%+v", len(b.calls), res)
	}
}

func TestPages(t *testing.T) {
	valid := []string{"/", "/terms", "/terms/*", "/products/:id", "/a-b/c_d.e"}
	for _, p := range valid {
		if !ValidPagePattern(p) {
			t.Errorf("%q should be valid", p)
		}
	}
	invalid := []string{"", "terms", "/terms/", "/*/a", "/a//b", "/a b", "/:", "/a?x=1", "/<script>", "/a/*/b"}
	for _, p := range invalid {
		if ValidPagePattern(p) {
			t.Errorf("%q should be invalid", p)
		}
	}
	m := []struct {
		pat, path string
		want      bool
	}{
		{"/terms", "/terms", true}, {"/terms", "/terms/", true}, {"/terms", "/terms/x", false},
		{"/terms/*", "/terms", true}, {"/terms/*", "/terms/a/b", true}, {"/terms/*", "/termsx", false},
		{"/products/:id", "/products/12", true}, {"/products/:id", "/products", false}, {"/products/:id", "/products/1/2", false},
		{"/", "/", true}, {"/", "/a", false}, {"/terms", "/terms?x=1#h", true},
	}
	for _, c := range m {
		if got := MatchPage(c.pat, c.path); got != c.want {
			t.Errorf("MatchPage(%q,%q)=%v", c.pat, c.path, got)
		}
	}
	rs := newRules(nil, "/terms/*")
	if !rs.IsNoAutoPage("/terms/privacy") || rs.IsNoAutoPage("/products") {
		t.Fatal("IsNoAutoPage")
	}
}

// ---- 用語集の同期 ----

type fakeAPI struct {
	log        []string
	failPut    string
	glossaries map[string]bool
	n          int
}

func (f *fakeAPI) CreateGlossary(_ context.Context, _ string, d map[string]string) (string, error) {
	f.n++
	id := fmt.Sprintf("g%d", f.n)
	f.log = append(f.log, "create:"+id)
	return id, nil
}
func (f *fakeAPI) PutDictionary(_ context.Context, id, lang, _ string) error {
	f.log = append(f.log, "put:"+id+":"+lang)
	if lang == f.failPut {
		return &APIError{Status: 500}
	}
	return nil
}
func (f *fakeAPI) DeleteDictionary(_ context.Context, id, lang string) error {
	f.log = append(f.log, "deldict:"+id+":"+lang)
	return nil
}
func (f *fakeAPI) DeleteGlossary(_ context.Context, id string) error {
	f.log = append(f.log, "delete:"+id)
	return nil
}
func (f *fakeAPI) CreateStyleRule(_ context.Context, lang, _ string, ins []Instruction) (string, error) {
	f.log = append(f.log, fmt.Sprintf("style:%s:%d", lang, len(ins)))
	return "s-" + lang, nil
}
func (f *fakeAPI) DeleteStyleRule(_ context.Context, id string) error {
	f.log = append(f.log, "delstyle:"+id)
	return nil
}

func TestSyncCreateUpdateDelete(t *testing.T) {
	api := &fakeAPI{}
	rs := newRules([]Rule{
		{Kind: KindTerm, Lang: "en", Source: "出品", Target: "listing"},
		{Kind: KindTerm, Lang: "ko", Source: "出品", Target: "등록"},
		{Kind: KindInstruction, Lang: "en", Source: "丁寧", Target: "Use polite tone"},
	})
	st := Sync(context.Background(), api, rs, State{}, true)
	if !st.OK() || st.GlossaryID != "g1" || st.Counts["en"] != 1 || st.Counts["ko"] != 1 || st.StyleIDs["en"] != "s-en" {
		t.Fatalf("%+v", st)
	}
	if g, s := st.Resources("en"); g != "g1" || s != "s-en" {
		t.Fatal(g, s)
	}
	if g, _ := st.Resources("zh"); g != "" {
		t.Fatal("zh has no glossary")
	}

	// 韓国語の用語を削除し、英語はそのまま。カスタムルールは作り直される。
	api.log = nil
	rs2 := newRules([]Rule{
		{Kind: KindTerm, Lang: "en", Source: "出品", Target: "listing"},
		{Kind: KindInstruction, Lang: "en", Source: "丁寧", Target: "Use polite tone"},
	})
	st2 := Sync(context.Background(), api, rs2, st, true)
	if !st2.OK() || st2.Counts["ko"] != 0 || st2.Counts["en"] != 1 {
		t.Fatalf("%+v log=%v", st2, api.log)
	}
	joined := strings.Join(api.log, ",")
	if !strings.Contains(joined, "deldict:g1:ko") || !strings.Contains(joined, "delstyle:s-en") {
		t.Fatal(joined)
	}

	// 用語がなくなったら、用語集ごと削除
	api.log = nil
	st3 := Sync(context.Background(), api, newRules(nil), st2, true)
	if st3.GlossaryID != "" || !strings.Contains(strings.Join(api.log, ","), "delete:g1") {
		t.Fatalf("%+v %v", st3, api.log)
	}
}

func TestSyncPartialFailureIsReported(t *testing.T) {
	api := &fakeAPI{failPut: "ko"}
	rs := newRules([]Rule{
		{Kind: KindTerm, Lang: "en", Source: "a", Target: "b"},
		{Kind: KindTerm, Lang: "ko", Source: "a", Target: "b"},
	})
	prev := State{GlossaryID: "g9", Counts: map[string]int{"ko": 0}}
	st := Sync(context.Background(), api, rs, prev, false)
	if st.OK() || st.Counts["en"] != 1 || st.Counts["ko"] != 0 || !st.StyleSkipped {
		t.Fatalf("%+v", st)
	}
}

func TestTermTSVDedup(t *testing.T) {
	tsv, n := termTSV([]Rule{{Source: "a", Target: "1"}, {Source: "a", Target: "2"}, {Source: "b", Target: "3"}})
	if n != 2 || tsv != "a\t1\nb\t3" {
		t.Fatalf("%q %d", tsv, n)
	}
}
