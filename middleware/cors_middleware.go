package middleware

import (
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// CORSMiddleware はVercelにデプロイされたフロントエンドからのクロスオリジンリクエストを許可する。
// 認証はCookieではなく Authorization ヘッダ(Firebase IDトークン)で行うため、AllowCredentials は不要。
// AllowOrigins は環境変数で明示的に許可されたオリジンのみに限定する(ワイルドカード禁止)。
func CORSMiddleware(allowOrigins []string) gin.HandlerFunc {
	return cors.New(cors.Config{
		AllowOrigins: allowOrigins,
		AllowMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		// X-Admin-Session は、管理画面のメール認証済みセッション(/api/admin/* だけに付く)
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", HeaderAdminSession},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: false,
		MaxAge:           12 * time.Hour,
	})
}
