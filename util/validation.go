package util

import (
	"net/url"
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
	emailCharsRe  = regexp.MustCompile(`^[A-Za-z0-9+\-*@.]{1,254}$`)
	emailFormatRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	addressRe     = regexp.MustCompile(`^[` + addressChars + `]{1,50}$`)
	// フリガナ: 全角カタカナと長音符。姓と名の間に空白(半角・全角)を入れられる(前後の空白は不可。呼び出し側でTrimする)。
	furiganaRe = regexp.MustCompile(`^[\x{30A1}-\x{30F6}\x{30FC} \x{3000}]{1,50}$`)
	passwordRe = regexp.MustCompile(`^[A-Za-z0-9+\-*@]{10,30}$`)
)

// IsValidUsername: 半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜10文字。
func IsValidUsername(s string) bool { return usernameRe.MatchString(s) }

// メールアドレスの長さの上限。RFC 5321 / 5322 の規定に合わせる。
//   - 全体 254文字(DBのusers.emailはVARCHAR(255)なので収まる)
//   - @より前(ローカル部) 64文字
const (
	maxEmailLength    = 254
	maxEmailLocalPart = 64
)

// IsValidEmailFormat: メールアドレスとして最低限の形式(1つの@とドメインの.)と、RFCの長さ上限
// (全体254文字・@より前64文字)を満たすか。Google認証のメールアドレスを含め、全ての登録に適用する。
func IsValidEmailFormat(s string) bool {
	if len(s) > maxEmailLength || strings.Count(s, "@") != 1 || !emailFormatRe.MatchString(s) {
		return false
	}
	return strings.Index(s, "@") <= maxEmailLocalPart
}

// IsValidEmailByPolicy: 形式に加え、許可文字(半角英数字と + - * @ .)の要件を満たすか。
// 長さは IsValidEmailFormat のRFC上限(254文字)。メール/パスワード登録(ユーザーが入力した値)に適用する。
func IsValidEmailByPolicy(s string) bool {
	return IsValidEmailFormat(s) && emailCharsRe.MatchString(s)
}

// IsValidAddress: 半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜50文字。
func IsValidAddress(s string) bool { return addressRe.MatchString(s) }

// IsValidFurigana: 全角カタカナ(長音含む)と、姓名の間の空白のみ、1〜50文字。前後に空白は付けられない。
func IsValidFurigana(s string) bool {
	return strings.TrimSpace(s) == s && furiganaRe.MatchString(s)
}

// IsValidAge: 10〜150。
func IsValidAge(age int) bool { return age >= 10 && age <= 150 }

// IsValidName: 1〜50文字(前後に空白なし)。
//
// 使えるのは「印字できる文字」(文字・結合記号・数字・句読点・記号。unicode.IsPrint)と、姓名の間の
// 半角/全角空白だけ。ゼロ幅スペース、双方向制御文字(U+202Eなど)、制御文字、私用領域、不正なUTF-8は、
// 画面上に見えないまま他人になりすます(表示を乱す)のに使えるため通さない。
// さらに、HTML/SQLで特別な意味を持つ記号( < > & " ' ` \ )も通さない。
func IsValidName(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 50 || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if r == '\u3000' { // 全角空白
			continue
		}
		if !unicode.IsPrint(r) || strings.ContainsRune("<>&\"'`\\", r) {
			return false
		}
	}
	return true
}

// IsValidAvatarURL: アバター画像のURL。空(未設定)か、https のURL(512文字以内、空白・制御文字なし、ユーザー情報なし)のみ。
// javascript: や data: などのスキームを通さない(画像やリンクのURLとして使われたときのXSS対策)。
func IsValidAvatarURL(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 512 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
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
