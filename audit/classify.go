package audit

import (
	"strconv"
	"strings"
)

// ルートの形("METHOD /api/...")ごとの、カテゴリと操作内容(日本語)。
// 管理画面のログ一覧で、カテゴリによる絞り込みとアイコン表示、操作内容の表示に使う。
var actionTable = map[string]struct{ category, summary string }{
	"POST /api/users/register":                       {"auth", "新規登録"},
	"POST /api/users/login":                          {"auth", "ログイン"},
	"POST /api/users/restore":                        {"account", "アカウントを復旧"},
	"PUT /api/users/me":                              {"account", "プロフィールを更新"},
	"DELETE /api/users/me":                           {"account", "退会"},
	"PUT /api/users/me/avatar":                       {"account", "プロフィール画像を更新"},
	"DELETE /api/users/me/avatar":                    {"account", "プロフィール画像を削除"},
	"POST /api/products":                             {"listing", "商品を出品"},
	"PUT /api/products/:id":                          {"listing", "商品を更新"},
	"DELETE /api/products/:id":                       {"listing", "出品を取り消し"},
	"POST /api/products/:id/like":                    {"like", "商品にいいね"},
	"DELETE /api/products/:id/like":                  {"like", "いいねを取り消し"},
	"POST /api/products/:id/purchase":                {"purchase", "商品を購入"},
	"POST /api/messages":                             {"message", "メッセージを送信"},
	"POST /api/me/sales/seen":                        {"purchase", "売れた商品を確認"},
	"POST /api/ai/generate-description":              {"ai", "AIで商品説明を生成"},
	"POST /api/ai/ask":                               {"ai", "AIに質問"},
	"POST /api/ai/analyze-image":                     {"ai", "AIで商品画像を分析"},
	"POST /api/ai/check-title":                       {"ai", "AIで商品名を確認"},
	"POST /api/ai/shorten-video":                     {"ai", "AIで動画を短縮"},
	"POST /api/price/analyze":                        {"ai", "価格分布を分析"},
	"POST /api/me/notices/read":                      {"message", "お知らせを既読にする"},
	"POST /api/me/notices/:id/read":                  {"message", "お知らせを既読にする"},
	"GET /api/admin/me":                              {"admin", "管理画面を開く"},
	"POST /api/admin/mfa/send":                       {"admin", "管理画面の認証コードを送信"},
	"POST /api/admin/mfa/verify":                     {"admin", "管理画面の認証コードを確認"},
	"POST /api/admin/mfa/logout":                     {"admin", "管理画面からログアウト"},
	"GET /api/admin/maintenance":                     {"admin", "メンテナンス設定を確認"},
	"PUT /api/admin/maintenance":                     {"admin", "メンテナンスモードを変更"},
	"PATCH /api/admin/users/:id":                     {"admin", "ユーザーのアカウントを変更"},
	"PUT /api/admin/admins":                          {"admin", "管理者権限を変更"},
	"POST /api/admin/notices":                        {"admin", "お知らせを送信"},
	"GET /api/admin/translation":                     {"admin", "翻訳設定を確認"},
	"PUT /api/admin/translation/rules":               {"admin", "翻訳ルールを変更"},
	"PUT /api/admin/translation/pages":               {"admin", "自動翻訳を禁止するページを変更"},
	"POST /api/admin/translation/manual":             {"admin", "確認済みの翻訳を登録"},
	"DELETE /api/admin/translation/manual/:id":       {"admin", "確認済みの翻訳を削除"},
	"POST /api/admin/translation/sync":               {"admin", "翻訳ルールをDeepLへ再反映"},
	"POST /api/admin/users/:id/messages/:mid/reveal": {"admin", "メッセージ内容を閲覧"},
}

// Classify は、ルートの形(例: "POST /api/products")から、カテゴリと操作内容を決める。
// 表に無い操作は、/api/admin/ 配下なら管理操作、それ以外は other とし、操作内容にはルートの形をそのまま入れる。
func Classify(action string) (category, summary string) {
	if v, ok := actionTable[action]; ok {
		return v.category, v.summary
	}
	if i := strings.Index(action, " "); i >= 0 && strings.HasPrefix(action[i+1:], "/api/admin/") {
		return "admin", "管理画面: " + action
	}
	return "other", action
}

// MessageRef は、メッセージの送信の監査ログに残す、メッセージのID。
// 管理画面の操作ログで、送信の操作(IP・ブラウザ)と保存されたメッセージを1つの行にまとめるために使う。
// 監査ログの詳細は " | " + この文字列 になる(dao/admin_activity_dao.go の結合条件と同じ形)。
func MessageRef(id uint) string { return "message_id=" + strconv.FormatUint(uint64(id), 10) }
