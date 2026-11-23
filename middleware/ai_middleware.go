package middleware

import (
	"net/http"

	"hackathon-backend/ai"

	"github.com/gin-gonic/gin"
)

// AIContext は、認証済みユーザーのIDを、AI呼び出し用のcontextに載せる。
// GeminiClient がこのIDで、ユーザーごとの1日の利用量を数え、上限を判定する。AuthMiddleware の後ろに置くこと。
func AIContext() gin.HandlerFunc {
	return func(c *gin.Context) {
		if id, ok := CurrentUserID(c); ok {
			c.Request = c.Request.WithContext(ai.WithUserID(c.Request.Context(), id))
		}
		c.Next()
	}
}

// AIQuota は、AIを使うルートの入口で、今日の利用上限に達していないかを確認する。
// 達していれば、動画のアップロード処理や外部の画像取得などの重い処理を始める前に 429 で止める。
// (GeminiClient 側にも同じ確認があり、こちらはその前段。)
func AIQuota(meter ai.Meter) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := CurrentUserID(c)
		if !ok || meter == nil {
			c.Next()
			return
		}
		if err := meter.Check(c.Request.Context(), id); err != nil {
			c.Set(ctxKeyQuotaExceeded, true) // 監査ログ・異常検知が参照する
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "本日のAI機能の利用上限に達しました。明日(0時を過ぎてから)またお試しください。",
				"code":  "AI_QUOTA_EXCEEDED",
			})
			return
		}
		c.Next()
	}
}
