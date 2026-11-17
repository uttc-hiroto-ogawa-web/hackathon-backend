package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// RateLimitPerUser は、ログイン中のユーザーごとに「window内にlimit回まで」へ制限する(固定ウィンドウ)。
// Gemini・外部の商品検索APIなど、1回ごとに費用や外部の利用枠を使うAPIの乱用防止用。
// 状態はこのインスタンスのメモリ上にあるため、Cloud Runの複数インスタンスでは「インスタンスごと」の制限になる。
// AuthMiddleware の後ろに置くこと(ユーザーIDで数える)。
func RateLimitPerUser(limit int, window time.Duration) gin.HandlerFunc {
	type bucket struct {
		count   int
		resetAt time.Time
	}
	var (
		mu      sync.Mutex
		buckets = map[uint]*bucket{}
	)

	return func(c *gin.Context) {
		userID, ok := CurrentUserID(c)
		if !ok {
			c.Next()
			return
		}
		now := time.Now()

		mu.Lock()
		// 期限切れの項目を掃除する(メモリが増え続けないように)
		if len(buckets) > 10000 {
			for id, b := range buckets {
				if now.After(b.resetAt) {
					delete(buckets, id)
				}
			}
		}
		b := buckets[userID]
		if b == nil || now.After(b.resetAt) {
			b = &bucket{resetAt: now.Add(window)}
			buckets[userID] = b
		}
		b.count++
		over := b.count > limit
		retryAfter := int(time.Until(b.resetAt).Seconds()) + 1
		mu.Unlock()

		if over {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "操作の回数が多すぎます。しばらくしてからお試しください。",
				"code":  "RATE_LIMITED",
			})
			return
		}
		c.Next()
	}
}
