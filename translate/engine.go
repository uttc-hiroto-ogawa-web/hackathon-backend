package translate

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
)

const (
	tagKeep = "k" // 翻訳しない語を囲むタグ
	tagVar  = "x" // 画面の文言の差し込み位置({p0} など)を囲むタグ
)

// 翻訳結果の出どころ。
const (
	SourceDeepL    = "deepl"
	SourceCache    = "cache"
	SourceManual   = "manual"   // 人が確認済みの翻訳(自動翻訳を禁止したページ)
	SourceOriginal = "original" // 翻訳せず原文(非表示語の変換だけ済み)
)

// Item は翻訳する1件の文章。
type Item struct {
	Text string
	// UI が true のときは、画面の文言(差し込み位置 {p0} などを含みうる)。false はユーザーが入力した文章。
	UI bool
}

// Result は翻訳結果。
type Result struct {
	Text   string
	Source string
}

var placeholderRe = regexp.MustCompile(`\{p\d{1,2}\}`)

// MaxBatchItems / MaxBatchBytes は、DeepLへ1回で送る件数・大きさの上限(DeepLの制限より小さく取る)。
const (
	MaxBatchItems = 40
	MaxBatchBytes = 90 * 1024
)

// prepared は、DeepLに渡す前の処理結果。
type prepared struct {
	masked string   // 非表示語を「**」にした原文(失敗時に表示する)
	src    string   // DeepLに渡すタグつきの文字列
	keeps  []string // 守った語(翻訳後に、すべて残っているか検証する)
	vars   []string // 差し込み位置(翻訳後に、すべて残っているか検証する)
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
var xmlUnescaper = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&#39;", "'", "&amp;", "&")

// prepare は、DeepLに渡す前の処理(非表示語の変換 → 翻訳しない語と差し込み位置の保護 → XMLのエスケープ)。
func prepare(rs *RuleSet, it Item) prepared {
	masked, _ := rs.Mask(SourceLang, it.Text)
	rt := []rune(masked)

	type mark struct {
		span
		keep bool
	}
	var marks []mark
	var varSpans []span
	if it.UI {
		for _, m := range placeholderRe.FindAllStringIndex(masked, -1) {
			// FindAllStringIndexはバイト位置。rune位置へ直す。
			s := len([]rune(masked[:m[0]]))
			e := s + len([]rune(masked[m[0]:m[1]]))
			varSpans = append(varSpans, span{s, e})
			marks = append(marks, mark{span{s, e}, false})
		}
	}
	for _, k := range rs.keepSpans(masked) {
		overlap := false
		for _, v := range varSpans {
			if k.start < v.end && v.start < k.end {
				overlap = true
				break
			}
		}
		if !overlap {
			marks = append(marks, mark{k, true})
		}
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].start < marks[j].start })

	p := prepared{masked: masked}
	var sb strings.Builder
	prev := 0
	for _, m := range marks {
		sb.WriteString(xmlEscaper.Replace(string(rt[prev:m.start])))
		inner := string(rt[m.start:m.end])
		if m.keep {
			p.keeps = append(p.keeps, inner)
			sb.WriteString("<" + tagKeep + ">" + xmlEscaper.Replace(inner) + "</" + tagKeep + ">")
		} else {
			p.vars = append(p.vars, inner)
			sb.WriteString("<" + tagVar + ">" + inner[1:len(inner)-1] + "</" + tagVar + ">")
		}
		prev = m.end
	}
	sb.WriteString(xmlEscaper.Replace(string(rt[prev:])))
	p.src = sb.String()
	return p
}

var (
	keepTagRe = regexp.MustCompile(`<` + tagKeep + `>(.*?)</` + tagKeep + `>`)
	varTagRe  = regexp.MustCompile(`<` + tagVar + `>(p\d{1,2})</` + tagVar + `>`)
)

// errRuleViolation は、翻訳結果がルールを守っていない(翻訳しない語が消えた・差し込み位置が壊れたなど)こと。
var errRuleViolation = errors.New("translation violates rules")

// finish は、DeepLから受け取った後の処理(タグの除去と検証 → 非表示語の変換)。
// 検証に失敗したら errRuleViolation(呼び出し側は原文を表示する)。
func finish(rs *RuleSet, lang string, p prepared, out string) (string, error) {
	var gotKeeps []string
	out = keepTagRe.ReplaceAllStringFunc(out, func(m string) string {
		inner := keepTagRe.FindStringSubmatch(m)[1]
		gotKeeps = append(gotKeeps, xmlUnescaper.Replace(inner))
		return inner
	})
	var gotVars []string
	out = varTagRe.ReplaceAllStringFunc(out, func(m string) string {
		name := varTagRe.FindStringSubmatch(m)[1]
		gotVars = append(gotVars, "{"+name+"}")
		return "{" + name + "}"
	})
	// 送ったときに「<」「>」はすべてエスケープ済み。残っていれば、想定外のタグ(壊れたタグを含む)。
	if strings.ContainsAny(out, "<>") {
		return "", errRuleViolation
	}
	if !sameMultiset(gotKeeps, p.keeps) || !sameMultiset(gotVars, p.vars) {
		return "", errRuleViolation
	}
	out = xmlUnescaper.Replace(out)
	// 守った語が、そのまま本文に残っていること(最後の確認)
	for _, k := range p.keeps {
		if !strings.Contains(out, k) {
			return "", errRuleViolation
		}
	}
	// 翻訳後の文章にある、翻訳先の言語の非表示語を「**」にする
	out, _ = rs.Mask(lang, out)
	return out, nil
}

func sameMultiset(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	count := map[string]int{}
	for _, s := range a {
		count[s]++
	}
	for _, s := range b {
		count[s]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// Engine は翻訳の処理(ルールの適用とDeepLの呼び出し)。キャッシュや回数制限は、呼び出し側(usecase)が行う。
type Engine struct {
	Backend Backend
	// Resources は、言語ごとの、DeepLの用語集IDとスタイルルールID(使わないなら空)。
	Resources func(lang string) (glossaryID, styleID string)
}

// Translate は、items を言語 lang へ翻訳する。lang が日本語のときは、DeepLを使わず、非表示語の変換だけを行う。
// 戻り値は items と同じ順・同じ件数。エラーのとき(DeepLの障害・上限)も、該当の項目は原文(非表示語の変換済み)で埋めて返し、
// 最初のエラーを返す。呼び出し側は、その項目をキャッシュしない。
func (e *Engine) Translate(ctx context.Context, rs *RuleSet, lang string, items []Item) ([]Result, error) {
	results := make([]Result, len(items))
	preps := make([]prepared, len(items))
	for i, it := range items {
		preps[i] = prepare(rs, it)
		results[i] = Result{Text: preps[i].masked, Source: SourceOriginal}
	}
	if lang == SourceLang || !IsTarget(lang) {
		return results, nil
	}

	var glossaryID, styleID string
	if e.Resources != nil {
		glossaryID, styleID = e.Resources(lang)
	}

	var firstErr error
	// 空の文章・記号だけの文章はDeepLへ送らない
	var idx []int
	for i, p := range preps {
		if strings.TrimSpace(p.masked) != "" {
			idx = append(idx, i)
		}
	}
	for len(idx) > 0 {
		n, size := 0, 0
		for n < len(idx) && n < MaxBatchItems && (n == 0 || size+len(preps[idx[n]].src) <= MaxBatchBytes) {
			size += len(preps[idx[n]].src)
			n++
		}
		chunk := idx[:n]
		idx = idx[n:]

		texts := make([]string, len(chunk))
		for j, i := range chunk {
			texts[j] = preps[i].src
		}
		outs, err := e.Backend.Translate(ctx, TranslateParams{Texts: texts, Lang: lang, GlossaryID: glossaryID, StyleID: styleID})
		var apiErr *APIError
		if err != nil && styleID != "" && errors.As(err, &apiErr) && apiErr.Status == 400 {
			// カスタムルール(スタイルルール)が原因で拒否されたときは、ルールなしでやり直す(用語集は維持する)
			outs, err = e.Backend.Translate(ctx, TranslateParams{Texts: texts, Lang: lang, GlossaryID: glossaryID})
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for j, i := range chunk {
			text, ferr := finish(rs, lang, preps[i], outs[j])
			if ferr != nil {
				continue // 原文のまま(安全側)。エラーとしては扱わず、キャッシュもしない
			}
			results[i] = Result{Text: text, Source: SourceDeepL}
		}
	}
	return results, firstErr
}
