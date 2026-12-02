package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/translate"
)

const (
	settingTranslationConfigVersion = "tr_config_version" // ルール・ページ・状態のどれかが変わるたびに増える(他のインスタンスが読み直す目印)
	settingTranslationRulesVersion  = "tr_rules_version"  // 翻訳結果に影響するルールが変わるたびに増える(保存した翻訳結果の版)
	settingTranslationState         = "tr_state"          // DeepLへの反映状況(JSON)

	// 1回のリクエストで翻訳できる量
	MaxTranslateItems     = 100
	MaxTranslateTextRunes = 5000
	MaxTranslateTotal     = 30000

	maxCachedUIRunes   = 300   // DBに保存する画面の文言の長さの上限(想定外の長い文章を保存しない)
	maxCacheRows       = 50000 // 保存する翻訳結果の行数の上限
	memCacheMaxEntries = 3000  // 利用者が入力した文章の、メモリ上の保存(再起動で消える)
	memCacheTTL        = time.Hour

	maxRules          = 2000
	maxTermsPerLang   = 1000
	maxInstructions   = 20
	maxPages          = 100
	maxManualEntries  = 2000
	maxManualListSize = 500
)

// 翻訳の状態を表す、利用者向けの理由(Unavailable)。
const (
	ReasonNone      = ""
	ReasonDisabled  = "disabled"    // DeepLが設定されていない
	ReasonBusy      = "unavailable" // DeepLの障害・上限(一時的に翻訳できない)
	ReasonLimit     = "limit"       // この利用者(またはサイト全体)の1日の上限
	ReasonNoAutoDoc = "manual_only" // 自動翻訳を禁止したページ
)

// TranslateItem / TranslateResult は翻訳APIの入出力。
type TranslateItem struct {
	Text string `json:"text"`
	// Kind は "ui"(画面の文言。{p0} などの差し込み位置を含みうる)か "user"(利用者が入力した文章)。
	Kind string `json:"kind"`
}

type TranslateResult struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

type TranslateResponse struct {
	Results      []TranslateResult `json:"results"`
	RulesVersion int64             `json:"rules_version"`
	// Reason は、原文のまま返した理由(空なら通常どおり)。画面は、しばらく後にやり直す・原文を表示する。
	Reason string `json:"reason,omitempty"`
}

// TranslationConfig は、フロントエンドが言語切り替えの表示に使う設定。
type TranslationConfig struct {
	Enabled      bool                 `json:"enabled"`
	Default      string               `json:"default"`
	Languages    []translate.Language `json:"languages"`
	RulesVersion int64                `json:"rules_version"`
	// NoAutoPages は自動翻訳を禁止するページ。HiddenLangs は非表示語がある言語。画面側の判定に使う(実際の処理はサーバーが行う)。
	NoAutoPages []string `json:"no_auto_pages"`
	HiddenLangs []string `json:"hidden_langs"`
}

type trSnapshot struct {
	rules         *translate.RuleSet
	state         translate.State
	configVersion int64
	ruleCount     map[string]int
}

type memEntry struct {
	text string
	at   time.Time
}

// TranslationService は、翻訳(利用者向け)と、翻訳ルールの管理(管理者向け)を行う。
type TranslationService struct {
	dao      dao.TranslationDAO
	settings dao.SettingsDAO
	backend  translate.Backend     // nil: 翻訳は無効
	glossary translate.GlossaryAPI // nil: DeepLへの反映はしない
	engine   *translate.Engine
	enabled  bool
	styleOn  bool

	snap atomic.Pointer[trSnapshot]
	// 管理画面の保存と、他の経路の読み直しが重ならないようにする
	adminMu sync.Mutex

	mem   map[string]memEntry
	memMu sync.Mutex

	meter *charMeter

	circuitMu    sync.Mutex
	circuitUntil time.Time
	failures     int
}

// TranslationOptions は TranslationService の設定。
type TranslationOptions struct {
	StyleRules  bool
	UserLimit   int
	AnonLimit   int
	GlobalLimit int
}

// NewTranslationService を作る。backend が nil なら翻訳は無効(日本語の表示だけ。非表示語の変換は行う)。
func NewTranslationService(d dao.TranslationDAO, s dao.SettingsDAO, backend translate.Backend, glossary translate.GlossaryAPI, opt TranslationOptions) *TranslationService {
	t := &TranslationService{
		dao: d, settings: s, backend: backend, glossary: glossary,
		enabled: backend != nil, styleOn: opt.StyleRules,
		mem:   map[string]memEntry{},
		meter: newCharMeter(opt.UserLimit, opt.AnonLimit, opt.GlobalLimit),
	}
	t.engine = &translate.Engine{
		Backend: backend,
		Resources: func(lang string) (string, string) {
			if sn := t.snap.Load(); sn != nil {
				return sn.state.Resources(lang)
			}
			return "", ""
		},
	}
	return t
}

// ---- 読み込み・定期的な読み直し ----

func (t *TranslationService) getInt(key string) int64 {
	v, found, err := t.settings.Get(key)
	if err != nil || !found {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return n
}

// Load はデータベースからルールと状態を読み込む。起動時と、他のインスタンスが設定を変えたときに呼ぶ。
func (t *TranslationService) Load() error {
	rows, err := t.dao.ListRules()
	if err != nil {
		return err
	}
	pages, err := t.dao.ListPages()
	if err != nil {
		return err
	}
	rules := make([]translate.Rule, 0, len(rows))
	count := map[string]int{}
	for _, r := range rows {
		rules = append(rules, translate.Rule{Kind: r.Kind, Lang: r.Lang, Source: r.Source, Target: r.Target})
		count[r.Kind]++
	}
	patterns := make([]string, 0, len(pages))
	for _, p := range pages {
		patterns = append(patterns, p.Pattern)
	}
	var st translate.State
	if v, found, _ := t.settings.Get(settingTranslationState); found {
		_ = json.Unmarshal([]byte(v), &st)
	}
	t.snap.Store(&trSnapshot{
		rules:         translate.NewRuleSet(t.getInt(settingTranslationRulesVersion), rules, patterns),
		state:         st,
		configVersion: t.getInt(settingTranslationConfigVersion),
		ruleCount:     count,
	})
	return nil
}

func (t *TranslationService) current() *trSnapshot {
	if sn := t.snap.Load(); sn != nil {
		return sn
	}
	// 読み込み前・読み込みに失敗している間は、ルールなしで動かす(非表示語は効かないため、起動時のLoad失敗は警告する)
	return &trSnapshot{rules: translate.NewRuleSet(0, nil, nil)}
}

// StartRefresher は、他のインスタンスの変更を取り込むため、設定の版を定期的に確認する。
// 前回の反映に失敗している場合は、DeepLへの反映もやり直す。
func (t *TranslationService) StartRefresher(ctx context.Context) {
	go func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		retry := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			sn := t.current()
			if v := t.getInt(settingTranslationConfigVersion); v != sn.configVersion {
				if err := t.Load(); err != nil {
					log.Printf("[translate] reload failed: %v", err)
				}
				continue
			}
			retry++
			if t.glossary != nil && !sn.state.OK() && retry%10 == 0 { // 約5分ごと
				t.adminMu.Lock()
				t.syncLocked(ctx, 0)
				t.adminMu.Unlock()
			}
		}
	}()
}

// Config はフロントエンドへ返す設定。
func (t *TranslationService) Config() TranslationConfig {
	rs := t.current().rules
	return TranslationConfig{
		Enabled: t.enabled, Default: translate.SourceLang, Languages: translate.Languages,
		RulesVersion: rs.Version, NoAutoPages: rs.NoAutoPages(), HiddenLangs: rs.HiddenLangs(),
	}
}

// ---- 翻訳(利用者向け) ----

func normalizeSource(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func hashText(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func cacheKey(lang string, version int64, ui bool, text string) string {
	kind := "u"
	if ui {
		kind = "i"
	}
	return hashText(lang, strconv.FormatInt(version, 10), kind, text)
}

// Translate は items を言語 lang へ翻訳する。path は、いま表示しているページ(自動翻訳を禁止したページの判定に使う)。
// actor は回数・文字数の制限に使う識別子("u:123" / "ip:...")。
//
// 失敗(DeepLの障害・上限・翻訳が無効)でもエラーにはせず、原文(非表示語の変換済み)を、理由つきで返す。
// 画面は、翻訳できなくても日本語で使い続けられる。
func (t *TranslationService) Translate(ctx context.Context, actor string, authed bool, lang, path string, items []TranslateItem) (TranslateResponse, error) {
	if _, ok := translate.Lookup(lang); !ok {
		return TranslateResponse{}, invalid("lang", "対応していない言語です。")
	}
	if len(items) == 0 || len(items) > MaxTranslateItems {
		return TranslateResponse{}, invalid("items", fmt.Sprintf("翻訳する文章は1〜%d件で指定してください。", MaxTranslateItems))
	}
	total := 0
	norm := make([]translate.Item, len(items))
	for i, it := range items {
		if it.Kind != "ui" && it.Kind != "user" {
			return TranslateResponse{}, invalid("items", "文章の種類が正しくありません。")
		}
		n := utf8.RuneCountInString(it.Text)
		if n > MaxTranslateTextRunes || !utf8.ValidString(it.Text) || strings.ContainsRune(it.Text, 0) {
			return TranslateResponse{}, invalid("items", "翻訳できない文章が含まれています。")
		}
		total += n
		norm[i] = translate.Item{Text: it.Text, UI: it.Kind == "ui"}
	}
	if total > MaxTranslateTotal {
		return TranslateResponse{}, invalid("items", "翻訳する文章が多すぎます。")
	}
	if len(path) > 200 {
		path = path[:200]
	}

	sn := t.current()
	rs := sn.rules
	resp := TranslateResponse{RulesVersion: rs.Version, Results: make([]TranslateResult, len(items))}

	// 日本語: 非表示語の変換だけ(DeepLは使わない)
	if lang == translate.SourceLang {
		res, _ := t.engine.Translate(ctx, rs, lang, norm)
		for i, r := range res {
			resp.Results[i] = TranslateResult{Text: r.Text, Source: r.Source}
		}
		return resp, nil
	}

	// 自動翻訳を禁止したページ: DeepLを使わず、人が確認済みの翻訳だけを表示する(無ければ原文)
	if rs.IsNoAutoPage(path) {
		resp.Reason = ReasonNoAutoDoc
		hashes := make([]string, len(items))
		for i, it := range norm {
			hashes[i] = hashText(normalizeSource(it.Text))
		}
		rows, err := t.dao.FindManual(lang, uniqueStrings(hashes))
		if err != nil {
			return resp, err
		}
		for i, it := range norm {
			text, _ := rs.Mask(translate.SourceLang, it.Text)
			source := translate.SourceOriginal
			if m := bestManual(rows, hashes[i], path); m != nil {
				text, _ = rs.Mask(lang, m.Translated)
				source = translate.SourceManual
			}
			resp.Results[i] = TranslateResult{Text: text, Source: source}
		}
		return resp, nil
	}

	original := func(reason string) (TranslateResponse, error) {
		res, _ := t.engine.Translate(ctx, rs, translate.SourceLang, norm) // 非表示語の変換だけ
		for i, r := range res {
			resp.Results[i] = TranslateResult{Text: r.Text, Source: translate.SourceOriginal}
		}
		resp.Reason = reason
		return resp, nil
	}
	if !t.enabled {
		return original(ReasonDisabled)
	}

	// 保存済みの翻訳結果(画面の文言はDB、利用者の入力はメモリ)
	keys := make([]string, len(items))
	var dbKeys []string
	for i, it := range norm {
		keys[i] = cacheKey(lang, rs.Version, it.UI, it.Text)
		if it.UI {
			dbKeys = append(dbKeys, keys[i])
		}
	}
	dbHits := map[string]string{}
	if len(dbKeys) > 0 {
		hits, err := t.dao.GetCache(uniqueStrings(dbKeys))
		if err != nil {
			log.Printf("[translate] cache read failed: %v", err)
		} else {
			dbHits = hits
		}
	}
	var missIdx []int
	for i, it := range norm {
		if it.UI {
			if text, ok := dbHits[keys[i]]; ok {
				resp.Results[i] = TranslateResult{Text: text, Source: translate.SourceCache}
				continue
			}
		} else if text, ok := t.memGet(keys[i]); ok {
			resp.Results[i] = TranslateResult{Text: text, Source: translate.SourceCache}
			continue
		}
		missIdx = append(missIdx, i)
	}
	if len(missIdx) == 0 {
		return resp, nil
	}

	fill := func(reason string) (TranslateResponse, error) {
		sub := make([]translate.Item, len(missIdx))
		for j, i := range missIdx {
			sub[j] = norm[i]
		}
		res, _ := t.engine.Translate(ctx, rs, translate.SourceLang, sub)
		for j, i := range missIdx {
			resp.Results[i] = TranslateResult{Text: res[j].Text, Source: translate.SourceOriginal}
		}
		resp.Reason = reason
		return resp, nil
	}

	if t.circuitOpen() {
		return fill(ReasonBusy)
	}
	chars := 0
	for _, i := range missIdx {
		chars += utf8.RuneCountInString(norm[i].Text)
	}
	if !t.meter.allow(actor, authed, chars) {
		return fill(ReasonLimit)
	}

	sub := make([]translate.Item, len(missIdx))
	for j, i := range missIdx {
		sub[j] = norm[i]
	}
	res, err := t.engine.Translate(ctx, rs, lang, sub)
	if err != nil {
		t.circuitFailure(err)
		t.meter.refund(actor, authed, chars)
		log.Printf("[translate] deepl failed: %v", err)
	} else {
		t.circuitSuccess()
	}
	var store []model.TranslationCache
	for j, i := range missIdx {
		resp.Results[i] = TranslateResult{Text: res[j].Text, Source: res[j].Source}
		if res[j].Source != translate.SourceDeepL {
			continue
		}
		if norm[i].UI {
			if utf8.RuneCountInString(norm[i].Text) <= maxCachedUIRunes {
				store = append(store, model.TranslationCache{Hash: keys[i], Lang: lang, RulesVersion: rs.Version, Text: res[j].Text})
			}
		} else {
			t.memPut(keys[i], res[j].Text)
		}
	}
	if len(store) > 0 {
		if n, err := t.dao.CountCache(); err == nil && n < maxCacheRows {
			if err := t.dao.PutCache(store); err != nil {
				log.Printf("[translate] cache write failed: %v", err)
			}
		}
	}
	if err != nil {
		resp.Reason = ReasonBusy
	}
	return resp, nil
}

func bestManual(rows []model.ManualTranslation, hash, path string) *model.ManualTranslation {
	var best *model.ManualTranslation
	for i := range rows {
		r := &rows[i]
		if r.SourceHash != hash {
			continue
		}
		if r.Scope == translate.AllLangs {
			if best == nil {
				best = r
			}
			continue
		}
		if translate.MatchPage(r.Scope, path) {
			return r // ページを指定した翻訳を優先
		}
	}
	return best
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---- 一時的な障害の扱い(続けて失敗するときは、しばらくDeepLを呼ばない) ----

func (t *TranslationService) circuitOpen() bool {
	t.circuitMu.Lock()
	defer t.circuitMu.Unlock()
	return time.Now().Before(t.circuitUntil)
}

func (t *TranslationService) circuitFailure(err error) {
	t.circuitMu.Lock()
	defer t.circuitMu.Unlock()
	var ae *translate.APIError
	switch {
	case errors.As(err, &ae) && ae.IsQuota():
		t.circuitUntil = time.Now().Add(30 * time.Minute) // DeepLの利用量の上限。すぐには回復しない
	case errors.Is(err, context.Canceled):
		// 利用者が画面を移動しただけ。障害としては数えない
	default:
		t.failures++
		if t.failures >= 3 {
			t.circuitUntil = time.Now().Add(30 * time.Second)
			t.failures = 0
		}
	}
}

func (t *TranslationService) circuitSuccess() {
	t.circuitMu.Lock()
	t.failures = 0
	t.circuitMu.Unlock()
}

// ---- 利用者の入力した文章のメモリ上の保存 ----

func (t *TranslationService) memGet(key string) (string, bool) {
	t.memMu.Lock()
	defer t.memMu.Unlock()
	e, ok := t.mem[key]
	if !ok || time.Since(e.at) > memCacheTTL {
		delete(t.mem, key)
		return "", false
	}
	return e.text, true
}

func (t *TranslationService) memPut(key, text string) {
	t.memMu.Lock()
	defer t.memMu.Unlock()
	if len(t.mem) >= memCacheMaxEntries {
		now := time.Now()
		for k, e := range t.mem {
			if now.Sub(e.at) > memCacheTTL {
				delete(t.mem, k)
			}
		}
		for k := range t.mem { // まだ多いときは、適当に半分を捨てる
			if len(t.mem) < memCacheMaxEntries/2 {
				break
			}
			delete(t.mem, k)
		}
	}
	t.mem[key] = memEntry{text: text, at: time.Now()}
}

// ---- 1日あたりの文字数の制限 ----

type charMeter struct {
	userLimit, anonLimit, globalLimit int
	mu                                sync.Mutex
	day                               string
	perActor                          map[string]int
	global                            int
}

func newCharMeter(user, anon, global int) *charMeter {
	return &charMeter{userLimit: user, anonLimit: anon, globalLimit: global, perActor: map[string]int{}}
}

func (m *charMeter) rollover() {
	today := time.Now().Format("2006-01-02")
	if m.day != today {
		m.day, m.perActor, m.global = today, map[string]int{}, 0
	}
}

func (m *charMeter) allow(actor string, authed bool, chars int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollover()
	limit := m.anonLimit
	if authed {
		limit = m.userLimit
	}
	if m.perActor[actor]+chars > limit || m.global+chars > m.globalLimit {
		return false
	}
	m.perActor[actor] += chars
	m.global += chars
	return true
}

func (m *charMeter) refund(actor string, authed bool, chars int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollover()
	m.perActor[actor] -= chars
	m.global -= chars
}

// ---- 管理画面(翻訳ルールの管理) ----

// RuleInput は、管理画面から受け取るルール。
type RuleInput struct {
	Kind   string `json:"kind"`
	Lang   string `json:"lang"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// ManualInput は、人が確認済みの翻訳の登録。
type ManualInput struct {
	Scope      string `json:"scope"`
	Lang       string `json:"lang"`
	SourceText string `json:"source_text"`
	Translated string `json:"translated_text"`
}

// TranslationOverview は管理画面に表示する内容。
type TranslationOverview struct {
	Enabled      bool                      `json:"enabled"`
	StyleEnabled bool                      `json:"style_enabled"`
	RulesVersion int64                     `json:"rules_version"`
	Rules        []model.TranslationRule   `json:"rules"`
	Pages        []string                  `json:"pages"`
	Manual       []model.ManualTranslation `json:"manual"`
	ManualTotal  int64                     `json:"manual_total"`
	Sync         SyncStatus                `json:"sync"`
	Languages    []translate.Language      `json:"languages"`
}

// SyncStatus はDeepLへの反映状況。
type SyncStatus struct {
	Applicable   bool           `json:"applicable"` // DeepLと連携していて、反映の対象か
	OK           bool           `json:"ok"`
	SyncedAt     *time.Time     `json:"synced_at,omitempty"`
	Terms        map[string]int `json:"terms"`        // 言語ごとの、用語集に反映済みの用語の数
	Instructions map[string]int `json:"instructions"` // 言語ごとの、カスタムルールに反映済みの指示の数
	StyleSkipped bool           `json:"style_skipped"`
	Errors       []string       `json:"errors,omitempty"`
}

func syncStatus(st translate.State, applicable, styleOn bool) SyncStatus {
	s := SyncStatus{Applicable: applicable, OK: st.OK(), Terms: st.Counts, Instructions: st.StyleCounts,
		StyleSkipped: !styleOn, Errors: st.Errors}
	if s.Terms == nil {
		s.Terms = map[string]int{}
	}
	if s.Instructions == nil {
		s.Instructions = map[string]int{}
	}
	if !st.SyncedAt.IsZero() {
		at := st.SyncedAt
		s.SyncedAt = &at
	}
	return s
}

// Overview は管理画面の表示内容。
func (t *TranslationService) Overview() (TranslationOverview, error) {
	rules, err := t.dao.ListRules()
	if err != nil {
		return TranslationOverview{}, err
	}
	pages, err := t.dao.ListPages()
	if err != nil {
		return TranslationOverview{}, err
	}
	manual, err := t.dao.ListManual(maxManualListSize)
	if err != nil {
		return TranslationOverview{}, err
	}
	total, err := t.dao.CountManual()
	if err != nil {
		return TranslationOverview{}, err
	}
	patterns := make([]string, 0, len(pages))
	for _, p := range pages {
		patterns = append(patterns, p.Pattern)
	}
	sn := t.current()
	return TranslationOverview{
		Enabled: t.enabled, StyleEnabled: t.styleOn, RulesVersion: sn.rules.Version,
		Rules: rules, Pages: patterns, Manual: manual, ManualTotal: total,
		Sync:      syncStatus(sn.state, t.glossary != nil, t.styleOn),
		Languages: translate.Languages,
	}, nil
}

func hasBadRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' || r == unicode.ReplacementChar {
			return true
		}
	}
	return false
}

func langLabel(code string) string {
	if l, ok := translate.Lookup(code); ok {
		return l.Label
	}
	return code
}

// validateRules は、ルールの一覧を検証し、整えた一覧(前後の空白を除いたもの)を返す。
func validateRules(in []RuleInput) ([]translate.Rule, error) {
	if len(in) > maxRules {
		return nil, invalid("rules", fmt.Sprintf("ルールは合計%d件までです。", maxRules))
	}
	out := make([]translate.Rule, 0, len(in))
	seen := map[string]bool{}
	termCount := map[string]int{}
	instrCount := map[string]int{}
	keepSet := map[string]bool{}
	var terms []translate.Rule
	for i, r := range in {
		field := fmt.Sprintf("rules[%d]", i)
		r.Source = strings.TrimSpace(r.Source)
		r.Target = strings.TrimSpace(r.Target)
		srcN, tgtN := utf8.RuneCountInString(r.Source), utf8.RuneCountInString(r.Target)

		switch r.Kind {
		case translate.KindTerm:
			if !translate.IsTarget(r.Lang) {
				return nil, invalid(field+".lang", "「特定の語の翻訳」の翻訳先は、日本語以外の言語を選んでください。")
			}
		case translate.KindKeep:
			r.Lang = translate.AllLangs
		case translate.KindHidden:
			if _, ok := translate.Lookup(r.Lang); !ok {
				return nil, invalid(field+".lang", "非表示語の言語が正しくありません。")
			}
		case translate.KindInstruction:
			if !translate.IsTarget(r.Lang) {
				return nil, invalid(field+".lang", "カスタムルールの翻訳先は、日本語以外の言語を選んでください。")
			}
		default:
			return nil, invalid(field+".kind", "ルールの種類が正しくありません。")
		}

		maxSrc, minSrc := 100, 1
		switch r.Kind {
		case translate.KindHidden:
			maxSrc, minSrc = 50, 2
		case translate.KindInstruction:
			maxSrc = 50
		}
		if srcN < minSrc || srcN > maxSrc {
			label := "語"
			if r.Kind == translate.KindInstruction {
				label = "見出し"
			}
			return nil, invalid(field+".source", fmt.Sprintf("%sは%d〜%d文字で入力してください。", label, minSrc, maxSrc))
		}
		if hasBadRune(r.Source) {
			return nil, invalid(field+".source", "改行・タブ・制御文字・見えない文字は使えません。")
		}
		switch r.Kind {
		case translate.KindTerm:
			if tgtN < 1 || tgtN > 100 {
				return nil, invalid(field+".target", "訳は1〜100文字で入力してください。")
			}
		case translate.KindInstruction:
			if tgtN < 1 || tgtN > 300 {
				return nil, invalid(field+".target", "指示は1〜300文字で入力してください。")
			}
		default:
			r.Target = "" // 訳は使わない
			tgtN = 0
		}
		if r.Kind == translate.KindTerm && hasBadRune(r.Target) {
			return nil, invalid(field+".target", "改行・タブ・制御文字・見えない文字は使えません。")
		}
		if r.Kind == translate.KindInstruction && strings.ContainsAny(r.Target, "\x00") {
			return nil, invalid(field+".target", "使えない文字が含まれています。")
		}

		key := r.Kind + "|" + r.Lang + "|" + string(translate.FoldWord(r.Source))
		if r.Kind == translate.KindTerm || r.Kind == translate.KindKeep {
			key = r.Kind + "|" + r.Lang + "|" + r.Source // 用語・翻訳しない語は、表記の違いも別の語として扱う
		}
		if seen[key] {
			return nil, invalid(field+".source", fmt.Sprintf("「%s」(%s)は重複しています。", r.Source, ruleKindLabel(r.Kind)))
		}
		seen[key] = true

		switch r.Kind {
		case translate.KindTerm:
			termCount[r.Lang]++
			if termCount[r.Lang] > maxTermsPerLang {
				return nil, invalid("rules", fmt.Sprintf("%sの用語は%d件までです。", langLabel(r.Lang), maxTermsPerLang))
			}
			terms = append(terms, translate.Rule{Kind: r.Kind, Lang: r.Lang, Source: r.Source})
		case translate.KindKeep:
			keepSet[r.Source] = true
		case translate.KindInstruction:
			instrCount[r.Lang]++
			if instrCount[r.Lang] > maxInstructions {
				return nil, invalid("rules", fmt.Sprintf("%sのカスタムルールは%d件までです。", langLabel(r.Lang), maxInstructions))
			}
		}
		out = append(out, translate.Rule{Kind: r.Kind, Lang: r.Lang, Source: r.Source, Target: r.Target})
	}
	// 同じ語を「翻訳しない」と「別の語に翻訳する」の両方には指定できない(どちらが優先か曖昧になるため)
	for _, term := range terms {
		if keepSet[term.Source] {
			return nil, invalid("rules", fmt.Sprintf("「%s」は、「翻訳しない語」と「特定の語の翻訳」の両方には指定できません。", term.Source))
		}
	}
	return out, nil
}

func ruleKindLabel(kind string) string {
	switch kind {
	case translate.KindTerm:
		return "特定の語の翻訳"
	case translate.KindKeep:
		return "翻訳しない語"
	case translate.KindHidden:
		return "非表示語"
	default:
		return "カスタムルール"
	}
}

// ReplaceRules は、翻訳ルールを全件置き換える(管理画面の「保存」)。保存後、DeepLの用語集・カスタムルールへ反映する。
func (t *TranslationService) ReplaceRules(ctx context.Context, adminID uint, in []RuleInput) (TranslationOverview, error) {
	rules, err := validateRules(in)
	if err != nil {
		return TranslationOverview{}, err
	}
	t.adminMu.Lock()
	defer t.adminMu.Unlock()

	rows := make([]model.TranslationRule, len(rules))
	by := adminID
	for i, r := range rules {
		rows[i] = model.TranslationRule{Kind: r.Kind, Lang: r.Lang, Source: r.Source, Target: r.Target, CreatedBy: &by}
	}
	if err := t.dao.ReplaceRules(rows); err != nil {
		return TranslationOverview{}, err
	}
	version := t.getInt(settingTranslationRulesVersion) + 1
	if err := t.settings.Set(settingTranslationRulesVersion, strconv.FormatInt(version, 10), adminID); err != nil {
		return TranslationOverview{}, err
	}
	if err := t.bumpConfig(adminID); err != nil {
		return TranslationOverview{}, err
	}
	if err := t.Load(); err != nil {
		return TranslationOverview{}, err
	}
	t.syncLocked(ctx, adminID)
	// 古い版の翻訳結果は使われないので消す(失敗しても動作には影響しない)
	if err := t.dao.DeleteCacheOtherThan(version); err != nil {
		log.Printf("[translate] cache cleanup failed: %v", err)
	}
	return t.Overview()
}

func (t *TranslationService) bumpConfig(adminID uint) error {
	v := t.getInt(settingTranslationConfigVersion) + 1
	return t.settings.Set(settingTranslationConfigVersion, strconv.FormatInt(v, 10), adminID)
}

// syncLocked は、現在のルールをDeepLへ反映し、状態を保存する(adminMu を持って呼ぶ)。
func (t *TranslationService) syncLocked(ctx context.Context, adminID uint) {
	if t.glossary == nil {
		return
	}
	sn := t.current()
	sctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	next := translate.Sync(sctx, t.glossary, sn.rules, sn.state, t.styleOn)
	b, err := json.Marshal(next)
	if err == nil {
		err = t.settings.Set(settingTranslationState, string(b), adminID)
	}
	if err != nil {
		log.Printf("[translate] failed to save sync state: %v", err)
	}
	if err == nil {
		_ = t.bumpConfig(adminID)
	}
	updated := *sn
	updated.state = next
	if v := t.getInt(settingTranslationConfigVersion); v != 0 {
		updated.configVersion = v
	}
	t.snap.Store(&updated)
	for _, e := range next.Errors {
		log.Printf("[translate] sync: %s", e)
	}
}

// Resync は、DeepLへの反映をやり直す(管理画面の「再反映」)。
func (t *TranslationService) Resync(ctx context.Context, adminID uint) (TranslationOverview, error) {
	t.adminMu.Lock()
	defer t.adminMu.Unlock()
	t.syncLocked(ctx, adminID)
	return t.Overview()
}

// ReplacePages は、自動翻訳を禁止するページを全件置き換える。
func (t *TranslationService) ReplacePages(adminID uint, patterns []string) (TranslationOverview, error) {
	if len(patterns) > maxPages {
		return TranslationOverview{}, invalid("pages", fmt.Sprintf("ページは%d件までです。", maxPages))
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(patterns))
	for i, p := range patterns {
		p = strings.TrimSpace(p)
		if !translate.ValidPagePattern(p) {
			return TranslationOverview{}, invalid(fmt.Sprintf("pages[%d]", i),
				"ページは「/」で始まるパスで指定してください(例: /terms 、/terms/* 、/products/:id)。使える文字は英数字と - _ . だけです。")
		}
		if seen[p] {
			return TranslationOverview{}, invalid(fmt.Sprintf("pages[%d]", i), fmt.Sprintf("「%s」は重複しています。", p))
		}
		seen[p] = true
		clean = append(clean, p)
	}
	sort.Strings(clean)
	t.adminMu.Lock()
	defer t.adminMu.Unlock()
	if err := t.dao.ReplacePages(clean); err != nil {
		return TranslationOverview{}, err
	}
	if err := t.bumpConfig(adminID); err != nil {
		return TranslationOverview{}, err
	}
	if err := t.Load(); err != nil {
		return TranslationOverview{}, err
	}
	return t.Overview()
}

// UpsertManual は、人が確認済みの翻訳を登録(同じページ・言語・原文なら上書き)する。
func (t *TranslationService) UpsertManual(adminID uint, in ManualInput) (TranslationOverview, error) {
	in.Scope = strings.TrimSpace(in.Scope)
	if in.Scope == "" {
		in.Scope = translate.AllLangs
	}
	if in.Scope != translate.AllLangs && !translate.ValidPagePattern(in.Scope) {
		return TranslationOverview{}, invalid("scope", "ページは「*」(どの禁止ページでも使う)か、「/」で始まるパスで指定してください。")
	}
	if !translate.IsTarget(in.Lang) {
		return TranslationOverview{}, invalid("lang", "翻訳先の言語は、日本語以外を選んでください。")
	}
	src := normalizeSource(in.SourceText)
	tr := strings.TrimSpace(strings.ReplaceAll(in.Translated, "\r\n", "\n"))
	if n := utf8.RuneCountInString(src); n < 1 || n > translate.MaxManualRunes {
		return TranslationOverview{}, invalid("source_text", fmt.Sprintf("原文(日本語)は1〜%d文字で入力してください。", translate.MaxManualRunes))
	}
	if n := utf8.RuneCountInString(tr); n < 1 || n > 2*translate.MaxManualRunes {
		return TranslationOverview{}, invalid("translated_text", fmt.Sprintf("翻訳文は1〜%d文字で入力してください。", 2*translate.MaxManualRunes))
	}
	if strings.ContainsRune(src, 0) || strings.ContainsRune(tr, 0) || !utf8.ValidString(src) || !utf8.ValidString(tr) {
		return TranslationOverview{}, invalid("source_text", "使えない文字が含まれています。")
	}
	if n, err := t.dao.CountManual(); err == nil && n >= maxManualEntries {
		return TranslationOverview{}, invalid("source_text", fmt.Sprintf("確認済みの翻訳は%d件までです。", maxManualEntries))
	}
	by := adminID
	m := &model.ManualTranslation{
		Scope: in.Scope, Lang: in.Lang, SourceHash: hashText(src), SourceText: src, Translated: tr, UpdatedBy: &by,
	}
	if err := t.dao.UpsertManual(m); err != nil {
		return TranslationOverview{}, err
	}
	return t.Overview()
}

// DeleteManual は、確認済みの翻訳を削除する。
func (t *TranslationService) DeleteManual(id uint) (TranslationOverview, error) {
	ok, err := t.dao.DeleteManual(id)
	if err != nil {
		return TranslationOverview{}, err
	}
	if !ok {
		return TranslationOverview{}, ErrTranslationNotFound
	}
	return t.Overview()
}
