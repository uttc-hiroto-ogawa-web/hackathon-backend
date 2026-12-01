// Package translate は、DeepL APIによる翻訳と、サイト独自の翻訳ルール(用語・翻訳しない語・非表示語・自動翻訳禁止ページ)を扱う。
// ルールの判定はすべてプログラムで行い(AIは使わない)、DeepL APIに渡す前と、受け取った後の両方で適用する。
package translate

// SourceLang はサイトの原文の言語(日本語)。翻訳しない(原文のまま・非表示語の変換だけ行う)。
const SourceLang = "ja"

// Language は、利用者が選べる表示言語。
type Language struct {
	Code  string `json:"code"`  // サイト内で使うコード
	Label string `json:"label"` // その言語での名前(ドロップダウンに表示)
	// DeepLTarget はDeepLの翻訳先の言語コード(地域つきの指定が必要な言語がある)。
	DeepLTarget string `json:"-"`
	// DeepLGlossary は、用語集・スタイルルールで使う言語コード(地域なし)。
	DeepLGlossary string `json:"-"`
}

// Languages は選べる言語の一覧(先頭が既定の日本語)。フロントエンドの src/i18n/languages.ts と同じ内容にすること。
var Languages = []Language{
	{Code: "ja", Label: "日本語"},
	{Code: "en", Label: "English", DeepLTarget: "EN-US", DeepLGlossary: "en"},
	{Code: "zh", Label: "简体中文", DeepLTarget: "ZH-HANS", DeepLGlossary: "zh"},
	{Code: "ko", Label: "한국어", DeepLTarget: "KO", DeepLGlossary: "ko"},
}

// Lookup は言語コードから言語を探す。
func Lookup(code string) (Language, bool) {
	for _, l := range Languages {
		if l.Code == code {
			return l, true
		}
	}
	return Language{}, false
}

// IsTarget は、翻訳先として使える言語(日本語以外)か。
func IsTarget(code string) bool {
	l, ok := Lookup(code)
	return ok && l.DeepLTarget != ""
}

// TargetCodes は翻訳先の言語コード(日本語以外)。
func TargetCodes() []string {
	var out []string
	for _, l := range Languages {
		if l.DeepLTarget != "" {
			out = append(out, l.Code)
		}
	}
	return out
}

// MaxManualRunes は、人が確認済みの翻訳の、原文の長さの上限(文字数)。翻訳文は、この2倍まで。
const MaxManualRunes = 5000
