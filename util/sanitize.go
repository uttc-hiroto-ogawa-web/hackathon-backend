// Package util は各層から使う小さな共通ヘルパーを置く。
package util

import "html"

// SanitizeText はユーザー入力のテキストに含まれるHTML特殊文字をエスケープし、
// 保存後にフロントエンドで意図せずHTMLとして解釈されるのを防ぐ(XSS対策)。
// なお、SQLインジェクション対策はGORMのプレースホルダ付きクエリ(dao層)で担保している。
func SanitizeText(input string) string {
	return html.EscapeString(input)
}
