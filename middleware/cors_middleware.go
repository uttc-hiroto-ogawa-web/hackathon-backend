package middleware

import (
	"time"
	
	"hackathon-backend/config"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// CORSMiddleware はVercelにデプロイされたフロントエンドからのクロスオリジンリクエストを許可する。
// 認証情報(Authorization ヘッダ / Cookie)を伴うリクエストに対応するため AllowCredentials を有効にし、
// AllowOrigins は環境変数で明示的に許可されたオリジンのみに限定する(ワイルドカード禁止 = CSRF対策の一部)。
func CORSMiddleware(allowedOrigins []string) gin.HandlerFunc {
	return cors.New(cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization", "X-CSRF-Token"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	})
}
