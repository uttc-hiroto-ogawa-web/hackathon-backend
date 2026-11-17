package util

import (
	"strings"
	"unicode"
)

// prohibitedKeywords は、フリマで出品が禁止されている物の代表的なキーワード(AI審査の前段の確実な足切り)。
// AIの判定は言い換え・誤字・プロンプトインジェクションで揺らぐ可能性があるため、明らかな語は
// AIを通さずに機械的に拒否する。ここに無い語はAI審査が判定する。
// ※ フロントエンド(src/utils/prohibited.ts)にも同じ一覧がある。変更する場合は両方を揃えること。
var prohibitedKeywords = []string{
	// 薬物
	"覚醒剤", "覚せい剤", "大麻", "マリファナ", "麻薬", "コカイン", "ヘロイン", "mdma", "lsd",
	"脱法ハーブ", "危険ドラッグ", "違法薬物", "シャブ",
	// 武器・爆発物・危険物
	"拳銃", "実銃", "実弾", "銃弾", "爆弾", "爆薬", "火薬", "手榴弾", "サリン", "毒ガス", "青酸",
	// 人権侵害・違法コンテンツ
	"児童ポルノ", "児ポ", "盗撮", "盗聴器", "個人情報リスト", "名簿売買",
	// 偽造・不正
	"偽札", "偽造紙幣", "偽造パスポート", "偽造免許", "クレジットカード番号", "不正アクセス",
	// 人身・臓器
	"臓器売買", "人身売買",
}

// normalizeForMatch は全角/半角・大文字小文字・空白や記号の差でキーワード判定をすり抜けられないよう、
// 比較用に正規化する(空白・記号を取り除き、小文字にし、全角英数字を半角にする)。
func normalizeForMatch(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'Ａ' && r <= 'Ｚ':
			r = r - 'Ａ' + 'a'
		case r >= 'ａ' && r <= 'ｚ':
			r = r - 'ａ' + 'a'
		case r >= '０' && r <= '９':
			r = r - '０' + '0'
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// ContainsProhibitedKeyword は、テキストに禁止キーワードが含まれるかを返す。
func ContainsProhibitedKeyword(text string) bool {
	normalized := normalizeForMatch(text)
	for _, kw := range prohibitedKeywords {
		if strings.Contains(normalized, normalizeForMatch(kw)) {
			return true
		}
	}
	return false
}
