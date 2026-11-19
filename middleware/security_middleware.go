package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// SecurityHeadersMiddleware はXSS/クリックジャッキング等への対策として標準的なセキュリティヘッダを付与する。
func SecurityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		// APIレスポンスはJSON/画像のみを想定しているため、厳格なCSPで安全側に倒す。
		c.Header("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		c.Header("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		c.Next()
	}
}

// BodyLimitMiddleware はリクエストボディの上限を設け、巨大なリクエストによるメモリ枯渇を防ぐ。
// overrides はルート(例: "/api/ai/shorten-video")ごとの個別の上限で、動画のアップロードなど大きなボディを
// 受け取るルートだけ引き上げるために使う(それ以外は defaultMax のまま)。
func BodyLimitMiddleware(defaultMax int64, overrides map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := defaultMax
		if v, ok := overrides[c.FullPath()]; ok {
			limit = v
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

// なお CSRF(Cross-Site Request Forgery)対策について:
// 本APIはCookieによるセッションを使わず、毎回 Authorization: Bearer <Firebase IDトークン> を
// 明示的に付与させる。ブラウザが自動送信するCookieに依存しないため、
// 攻撃サイトからの偽造リクエストは認証を通過できない。このため追加のCSRFトークンは不要。
