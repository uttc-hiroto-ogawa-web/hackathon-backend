package translate

import (
	"sort"
	"strings"
)

// ルールの種類。
const (
	KindTerm        = "term"        // 特定の語を、指定の訳にする(翻訳先の言語ごと。DeepLの用語集)
	KindKeep        = "keep"        // 特定の語は、翻訳しない(原文のまま)
	KindHidden      = "hidden"      // 非表示語(入力は許容し、表示と翻訳では「**」にする)
	KindInstruction = "instruction" // DeepLのカスタムルール(翻訳の書き方の指示。スタイルルール)
)

// AllLangs は「すべての言語」を表す(翻訳しない語に使う)。
const AllLangs = "*"

// Rule は1件のルール。
type Rule struct {
	Kind string
	Lang string
	// Source は、語(term/keep/hidden)または指示の見出し(instruction)。
	Source string
	// Target は、訳(term)または指示の本文(instruction)。
	Target string
}

// RuleSet は、判定に使うルールの、変更されない写し。
type RuleSet struct {
	Version int64

	hidden   map[string][][]rune // 言語 → 非表示語(Fold済み)
	keep     []string            // 翻訳しない語(長い順)
	terms    map[string][]Rule   // 翻訳先の言語 → 用語
	instruct map[string][]Rule   // 翻訳先の言語 → カスタムルール
	pages    []string            // 自動翻訳を禁止するページのパターン
}

// NewRuleSet はルールの一覧から判定用の写しを作る。
func NewRuleSet(version int64, rules []Rule, pagePatterns []string) *RuleSet {
	rs := &RuleSet{
		Version:  version,
		hidden:   map[string][][]rune{},
		terms:    map[string][]Rule{},
		instruct: map[string][]Rule{},
		pages:    append([]string(nil), pagePatterns...),
	}
	for _, r := range rules {
		switch r.Kind {
		case KindHidden:
			rs.hidden[r.Lang] = append(rs.hidden[r.Lang], FoldWord(r.Source))
		case KindKeep:
			rs.keep = append(rs.keep, r.Source)
		case KindTerm:
			rs.terms[r.Lang] = append(rs.terms[r.Lang], r)
		case KindInstruction:
			rs.instruct[r.Lang] = append(rs.instruct[r.Lang], r)
		}
	}
	// 長い語を先に判定する(「iPhone ケース」と「iPhone」が両方あるとき、長いほうを守る)
	sort.SliceStable(rs.keep, func(i, j int) bool { return len([]rune(rs.keep[i])) > len([]rune(rs.keep[j])) })
	return rs
}

// Mask は、言語 lang の非表示語を「**」にする。
func (rs *RuleSet) Mask(lang, text string) (string, bool) {
	return MaskWords(text, rs.hidden[lang])
}

// Terms / Instructions は、DeepLへ同期する内容。
func (rs *RuleSet) Terms(lang string) []Rule        { return rs.terms[lang] }
func (rs *RuleSet) Instructions(lang string) []Rule { return rs.instruct[lang] }

// KeepSpans は、text(原文)の中の「翻訳しない語」の範囲(重ならない)を返す。完全一致(大文字小文字も区別)。
func (rs *RuleSet) keepSpans(text string) []span {
	if len(rs.keep) == 0 {
		return nil
	}
	rt := []rune(text)
	var spans []span
	taken := make([]bool, len(rt)+1)
	for _, k := range rs.keep {
		kr := []rune(k)
		if len(kr) == 0 || len(kr) > len(rt) {
			continue
		}
		for i := 0; i+len(kr) <= len(rt); i++ {
			if !runesEqual(rt[i:i+len(kr)], kr) {
				continue
			}
			overlap := false
			for j := i; j < i+len(kr); j++ {
				if taken[j] {
					overlap = true
					break
				}
			}
			if overlap {
				continue
			}
			for j := i; j < i+len(kr); j++ {
				taken[j] = true
			}
			spans = append(spans, span{i, i + len(kr)})
			i += len(kr) - 1
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	return spans
}

// ---- 自動翻訳を禁止するページ ----

// NormalizePath は、ページのパス(?以降・#以降・末尾の「/」を除く)をそろえる。
func NormalizePath(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if p == "" || p[0] != '/' {
		return "/"
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
		if p == "" {
			p = "/"
		}
	}
	return p
}

// ValidPagePattern は、ページのパターンの形が正しいか。
// 「/terms」(完全一致)・「/products/:id」(:名前 は1区間なら何でも)・「/terms/*」(末尾の * は配下すべて)が使える。
func ValidPagePattern(p string) bool {
	if len(p) == 0 || len(p) > 100 || p[0] != '/' {
		return false
	}
	if p == "/" {
		return true
	}
	segs := strings.Split(p[1:], "/")
	for i, s := range segs {
		switch {
		case s == "":
			return false
		case s == "*":
			if i != len(segs)-1 {
				return false
			}
		case s[0] == ':':
			if len(s) < 2 || !allSafe(s[1:]) {
				return false
			}
		default:
			if !allSafe(s) {
				return false
			}
		}
	}
	return true
}

func allSafe(s string) bool {
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.'
		if !ok {
			return false
		}
	}
	return true
}

// MatchPage は、パス path がパターン pattern に当てはまるか。
func MatchPage(pattern, path string) bool {
	path = NormalizePath(path)
	if pattern == "/" {
		return path == "/"
	}
	ps := strings.Split(pattern[1:], "/")
	xs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for i, s := range ps {
		if s == "*" {
			return len(xs) >= i // 「/terms/*」は「/terms」自身にも当てはまる
		}
		if i >= len(xs) {
			return false
		}
		if s[0] == ':' {
			continue
		}
		if s != xs[i] {
			return false
		}
	}
	return len(xs) == len(ps)
}

// IsNoAutoPage は、path が自動翻訳を禁止するページか。
func (rs *RuleSet) IsNoAutoPage(path string) bool {
	for _, p := range rs.pages {
		if MatchPage(p, path) {
			return true
		}
	}
	return false
}

// HiddenLangs は、非表示語が登録されている言語(画面が、日本語表示でもサーバーで変換する必要があるかの判断に使う)。
func (rs *RuleSet) HiddenLangs() []string {
	var out []string
	for _, l := range Languages {
		if len(rs.hidden[l.Code]) > 0 {
			out = append(out, l.Code)
		}
	}
	return out
}

// NoAutoPages は、自動翻訳を禁止するページのパターン。
func (rs *RuleSet) NoAutoPages() []string { return append([]string{}, rs.pages...) }
