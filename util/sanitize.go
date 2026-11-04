// Package util は各層から使う小さな共通ヘルパーを置く。
package util

import (
	"html"
	"strings"
)

// SanitizeText はユーザー入力のテキストに含まれるHTML特殊文字をエスケープし、
// 保存後にフロントエンドで意図せずHTMLとして解釈されるのを防ぐ(XSS対策)。
// なお、SQLインジェクション対策はGORMのプレースホルダ付きクエリ(dao層)で担保している。
func SanitizeText(input string) string {
	return html.EscapeString(input)
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLike はLIKE検索のワイルドカード文字(% _ \)をエスケープする。
// キーワード検索で「%」だけを入力して全件ヒットさせるような使われ方を防ぐ。
func EscapeLike(input string) string {
	return likeEscaper.Replace(input)
}
