package middleware

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const csrfCookieName = "csrf_token"
const csrfHeaderName = "X-CSRF-Token"

// SecurityHeadersMiddleware はXSS/クリックジャッキング等への対策として標準的なセキュリティヘッダを付与する。
func SecurityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("X-XSS-Protection", "1; mode=block")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		// APIレスポンスはJSONのみを想定しているため、厳格なCSPで安全側に倒す。
		c.Header("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		c.Header("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		c.Next()
	}
}

// CSRFMiddleware はDouble Submit Cookieパターンで CSRF (Cross-Site Request Forgery) を防止する。
// GET/HEAD/OPTIONSのような副作用のないメソッドはスキップし、
// 状態変更を伴うメソッド(POST/PUT/PATCH/DELETE)ではCookieとヘッダのトークン一致を要求する。
// なお、Firebase IDトークンをAuthorizationヘッダで送るAPI設計そのものもCSRF耐性を高めるが、
// Cookieベースのセッションを併用する場合に備えて多層防御として用意する。
func CSRFMiddleware(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isSafeMethod(c.Request.Method) {
			// 安全なメソッドのレスポンスでトークンを発行し、フロントエンドが以後のヘッダに付与できるようにする。
			ensureCSRFCookie(c, secret)
			c.Next()
			return
		}

		cookieToken, err := c.Cookie(csrfCookieName)
		if err != nil || cookieToken == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "csrf token cookie missing"})
			return
		}
		headerToken := c.GetHeader(csrfHeaderName)
		if headerToken == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "csrf token header missing"})
			return
		}
		if !validCSRFToken(cookieToken, secret) || !hmac.Equal([]byte(cookieToken), []byte(headerToken)) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "invalid csrf token"})
			return
		}
		c.Next()
	}
}

func isSafeMethod(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func ensureCSRFCookie(c *gin.Context, secret string) {
	if existing, err := c.Cookie(csrfCookieName); err == nil && existing != "" && validCSRFToken(existing, secret) {
		return
	}
	token := generateCSRFToken(secret)
	// SameSite=Strict + HttpOnly=false (フロントJSがヘッダへコピーする必要があるため読み取り可能にする)
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(csrfCookieName, token, 3600*24, "/", "", true, false)
}

func generateCSRFToken(secret string) string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	signed := mac.Sum(raw)
	return base64.URLEncoding.EncodeToString(signed)
}

func validCSRFToken(token, secret string) bool {
	decoded, err := base64.URLEncoding.DecodeString(token)
	if err != nil || len(decoded) < 32 {
		return false
	}
	raw := decoded[:32]
	expectedSig := decoded[32:]

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	expected := mac.Sum(nil)

	return hmac.Equal(expected, expectedSig)
}
