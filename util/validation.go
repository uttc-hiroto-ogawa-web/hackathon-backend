package util

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 入力値バリデーション。要件(半角英数字と特定の記号 + - * @ のみ許可)に対応する。
// フロントエンド(src/utils/validation.ts)と同じ規則を持たせ、
// フロントを迂回した直接リクエストにもサーバー側で必ず適用する。

// ユーザー名・住所で許可する文字。「許可リスト方式」で、ここに無い文字は一切通さない。
//
//   - 半角英数字と + - * @
//   - ひらがな  U+3041〜U+3096(ぁ〜ゖ)
//   - カタカナ  U+30A1〜U+30F6(ァ〜ヶ)と長音符 U+30FC(ー)。全角のみで、半角カナ(U+FF66〜)は含まない
//   - 漢字      U+4E00〜U+9FFF(CJK統合漢字)と踊り字 U+3005(々)
//
// 許可リスト方式なので、< > & " ' ` \ 、制御文字、ゼロ幅文字、結合文字、全角記号、絵文字、
// 異体字セレクタなど、HTML/SQL/不可視文字によるなりすましに使える文字は構造上入らない。
// いずれもBMP内のため、文字数(ルーン数)はフロントエンド(JavaScriptのUTF-16単位)とも一致する。
const (
	japaneseChars = `\x{3041}-\x{3096}\x{30A1}-\x{30F6}\x{30FC}\x{3005}\x{4E00}-\x{9FFF}`
	usernameChars = `A-Za-z0-9+\-*@` + japaneseChars
	addressChars  = `A-Za-z0-9+\-*@` + japaneseChars
)

var (
	usernameRe = regexp.MustCompile(`^[` + usernameChars + `]{1,10}$`)
	// メールアドレスは「.」(ドメイン区切り)が無いと成立しないため、要件の許可文字に「.」のみ追加している。
	emailCharsRe  = regexp.MustCompile(`^[A-Za-z0-9+\-*@.]{1,20}$`)
	emailFormatRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	addressRe     = regexp.MustCompile(`^[` + addressChars + `]{1,50}$`)
	furiganaRe    = regexp.MustCompile(`^[\x{30A1}-\x{30F6}\x{30FC}]{1,50}$`)
	passwordRe    = regexp.MustCompile(`^[A-Za-z0-9+\-*@]{10,30}$`)
)

// IsValidUsername: 半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜10文字。
func IsValidUsername(s string) bool { return usernameRe.MatchString(s) }

// IsValidEmailFormat: メールアドレスとして最低限の形式(1つの@とドメインの.)を満たすか。
func IsValidEmailFormat(s string) bool {
	return len(s) <= 255 && strings.Count(s, "@") == 1 && emailFormatRe.MatchString(s)
}

// IsValidEmailByPolicy: 形式に加え、許可文字・1〜20文字の要件を満たすか(メール/パスワード登録時に適用)。
func IsValidEmailByPolicy(s string) bool {
	return IsValidEmailFormat(s) && emailCharsRe.MatchString(s)
}

// IsValidAddress: 半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜50文字。
func IsValidAddress(s string) bool { return addressRe.MatchString(s) }

// IsValidFurigana: 全角カタカナ(長音含む)のみ、1〜50文字。
func IsValidFurigana(s string) bool { return furiganaRe.MatchString(s) }

// IsValidAge: 10〜150。
func IsValidAge(age int) bool { return age >= 10 && age <= 150 }

// IsValidName: 1〜50文字で、制御文字およびHTML/SQLで特別な意味を持つ記号( < > & " ' ` \ )を含まない。
func IsValidName(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 50 || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || strings.ContainsRune("<>&\"'`\\", r) {
			return false
		}
	}
	return true
}

// IsValidPassword: 10〜30文字、許可文字のみ、かつ「英字・数字・記号」のうち2種類以上を使用。
// (パスワード自体はFirebaseが保持する。サーバーは受け取らないため、主にテストとフロントとの規則共有用。)
func IsValidPassword(s string) bool {
	if !passwordRe.MatchString(s) {
		return false
	}
	var letter, digit, symbol bool
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			letter = true
		default:
			symbol = true
		}
	}
	kinds := 0
	for _, b := range []bool{letter, digit, symbol} {
		if b {
			kinds++
		}
	}
	return kinds >= 2
}
