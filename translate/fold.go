package translate

import "strings"

// Fold は、語の一致判定のために文字をそろえる(1文字は1文字のまま、位置がずれない)。
//   - 全角の英数字・記号 → 半角
//   - 英大文字 → 小文字
//   - カタカナ → ひらがな
//
// 「ＡＢＣ」「abc」「ABC」、「バカ」「ばか」を同じ語として扱い、表記を変えた回避を防ぐ。
func Fold(r rune) rune {
	switch {
	case r >= 0xFF01 && r <= 0xFF5E: // 全角ASCII
		r = r - 0xFF01 + 0x21
	case r == 0x3000:
		r = ' '
	case r >= 0x30A1 && r <= 0x30F6: // カタカナ → ひらがな
		r -= 0x60
	}
	if r >= 'A' && r <= 'Z' {
		r += 'a' - 'A'
	}
	return r
}

func foldRunes(s string) []rune {
	rs := []rune(s)
	for i, r := range rs {
		rs[i] = Fold(r)
	}
	return rs
}

// span は rune 単位の範囲 [start, end)。
type span struct{ start, end int }

func isWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_'
}

func isASCIIWord(rs []rune) bool {
	if len(rs) == 0 {
		return false
	}
	for _, r := range rs {
		if !isWordRune(r) {
			return false
		}
	}
	return true
}

// findSpans は、text(を Fold したもの)の中で、words(を Fold したもの)が現れる範囲をすべて返す。重なりは結合する。
// 英数字だけの語は、単語の境界でだけ一致させる("class" の中の "ass" には反応させない)。
// 日本語などは単語の区切りが無いため、部分一致で判定する。
func findSpans(text []rune, words [][]rune) []span {
	var spans []span
	for _, w := range words {
		if len(w) == 0 || len(w) > len(text) {
			continue
		}
		boundary := isASCIIWord(w)
		for i := 0; i+len(w) <= len(text); i++ {
			if !runesEqual(text[i:i+len(w)], w) {
				continue
			}
			if boundary {
				if i > 0 && isWordRune(text[i-1]) {
					continue
				}
				if i+len(w) < len(text) && isWordRune(text[i+len(w)]) {
					continue
				}
			}
			spans = append(spans, span{i, i + len(w)})
		}
	}
	return mergeSpans(spans)
}

func runesEqual(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mergeSpans(spans []span) []span {
	if len(spans) < 2 {
		return spans
	}
	// 開始位置の昇順に並べてから結合する(件数は少ないので単純な挿入ソート)
	for i := 1; i < len(spans); i++ {
		for j := i; j > 0 && spans[j].start < spans[j-1].start; j-- {
			spans[j], spans[j-1] = spans[j-1], spans[j]
		}
	}
	out := []span{spans[0]}
	for _, s := range spans[1:] {
		last := &out[len(out)-1]
		if s.start <= last.end {
			if s.end > last.end {
				last.end = s.end
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

// HiddenMask は、非表示語を置き換える文字列。
const HiddenMask = "**"

// MaskWords は、text の中の非表示語(表記ゆれを無視して一致)を「**」に置き換える。
// 入力そのもの(データベースの値)は変えず、表示・翻訳に使う文字列にだけ使う。
func MaskWords(text string, words [][]rune) (string, bool) {
	if len(words) == 0 || text == "" {
		return text, false
	}
	rs := []rune(text)
	spans := findSpans(foldRunes(text), words)
	if len(spans) == 0 {
		return text, false
	}
	var sb strings.Builder
	prev := 0
	for _, s := range spans {
		sb.WriteString(string(rs[prev:s.start]))
		sb.WriteString(HiddenMask)
		prev = s.end
	}
	sb.WriteString(string(rs[prev:]))
	return sb.String(), true
}

// FoldWord は、ルールに登録された語を、判定用にそろえる。
func FoldWord(s string) []rune { return foldRunes(s) }
