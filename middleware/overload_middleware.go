package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// CodeServiceOverloaded は「サイト全体が混み合っている」ときの503に付けるコード。
// フロントエンドはこのコードの503だけを、サイト独自の全画面の案内(503画面)で表示する。
// 商品情報の取得失敗など、機能ごとの503には別のコード(PRICE_UNAVAILABLE など)を付けるので、全画面にはならない。
const CodeServiceOverloaded = "SERVICE_OVERLOADED"

// OverloadMiddleware は、同時に処理するリクエスト数の上限を設ける。
// 上限を超えたリクエストは待たせずに 503 + Retry-After で断り、
// 処理中のリクエスト(AI呼び出しや価格分布など時間のかかるもの)が詰まってサーバー全体が応答しなくなるのを防ぐ。
// max が0以下なら無効。ヘルスチェック(/health)は対象外。
// CORSミドルウェアより後ろに置くこと(503にもCORSヘッダが付き、ブラウザがステータスを読める)。
func OverloadMiddleware(max int) gin.HandlerFunc {
	if max <= 0 {
		return func(c *gin.Context) { c.Next() }
	}
	slots := make(chan struct{}, max)
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/health" {
			c.Next()
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			c.Next()
		default:
			c.Header("Retry-After", "10")
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": "ただいまアクセスが集中しています。しばらく待ってから、もう一度お試しください。",
				"code":  CodeServiceOverloaded,
			})
		}
	}
}
