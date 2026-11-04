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
var (
	usernameRe = regexp.MustCompile(`^[A-Za-z0-9+\-*@]{1,10}$`)
	// メールアドレスは「.」(ドメイン区切り)が無いと成立しないため、要件の許可文字に「.」のみ追加している。
	emailCharsRe  = regexp.MustCompile(`^[A-Za-z0-9+\-*@.]{1,20}$`)
	emailFormatRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	addressRe     = regexp.MustCompile(`^[A-Za-z0-9+\-*@]{1,50}$`)
	furiganaRe    = regexp.MustCompile(`^[\x{30A1}-\x{30F6}\x{30FC}]{1,50}$`)
	passwordRe    = regexp.MustCompile(`^[A-Za-z0-9+\-*@]{10,30}$`)
)

// IsValidUsername: 半角英数字と + - * @ のみ、1〜10文字。
func IsValidUsername(s string) bool { return usernameRe.MatchString(s) }

// IsValidEmailFormat: メールアドレスとして最低限の形式(1つの@とドメインの.)を満たすか。
func IsValidEmailFormat(s string) bool {
	return len(s) <= 255 && strings.Count(s, "@") == 1 && emailFormatRe.MatchString(s)
}

// IsValidEmailByPolicy: 形式に加え、許可文字・1〜20文字の要件を満たすか(メール/パスワード登録時に適用)。
func IsValidEmailByPolicy(s string) bool {
	return IsValidEmailFormat(s) && emailCharsRe.MatchString(s)
}

// IsValidAddress: 半角英数字と + - * @ のみ、1〜50文字。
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
