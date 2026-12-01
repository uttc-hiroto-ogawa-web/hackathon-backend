package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// CodeMaintenance はメンテナンスモード中のエラーコード。フロントエンドがメンテナンス画面を出す目印。
const CodeMaintenance = "MAINTENANCE_MODE"

// maintenanceExempt は、メンテナンス中でも通す、ルートの形("METHOD /route")。
// 管理画面にログインして、メンテナンスを解除できるようにするためのもの。
var maintenanceExempt = map[string]bool{
	"GET /health":              true,
	"GET /api/maintenance":     true, // メンテナンス中かどうかの確認(公開)
	"GET /api/users/me":        true, // ログイン後に、自分の情報(管理者権限を含む)を取得する
	"POST /api/users/login":    true,
	"GET /api/i18n/config":     true, // 言語の切り替え(メンテナンス画面も翻訳する)
	"POST /api/i18n/translate": true,
}

// MaintenanceMiddleware は、メンテナンスモード中、管理画面のAPI(/api/admin/ 以下)と上の例外以外を 503(MAINTENANCE_MODE)で止める。
// 管理画面のAPIは、通常どおり、ログインと管理者権限の確認を行う。
func MaintenanceMiddleware(state func() (enabled bool, message string)) gin.HandlerFunc {
	return func(c *gin.Context) {
		enabled, message := state()
		if !enabled {
			c.Next()
			return
		}
		route := c.FullPath()
		if strings.HasPrefix(route, "/api/admin/") || maintenanceExempt[c.Request.Method+" "+route] {
			c.Next()
			return
		}
		c.Header("Retry-After", "600")
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
			"error":   "ただいまメンテナンス中です。",
			"message": message,
			"code":    CodeMaintenance,
		})
	}
}
