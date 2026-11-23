package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// keyedLimiter は、キー(ユーザーID・IPなど)ごとに「window内にlimit回まで」へ制限する(固定ウィンドウ)。
// 状態はこのインスタンスのメモリ上にあるため、Cloud Runの複数インスタンスでは「インスタンスごと」の制限になる。
type keyedLimiter struct {
	limit  int
	window time.Duration
	mu     sync.Mutex
	items  map[string]*bucket
}

type bucket struct {
	count   int
	resetAt time.Time
}

func newKeyedLimiter(limit int, window time.Duration) *keyedLimiter {
	return &keyedLimiter{limit: limit, window: window, items: map[string]*bucket{}}
}

// hit は1回数え、制限を超えたかと、解除までの秒数を返す。
func (l *keyedLimiter) hit(key string) (over bool, retryAfter int) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	// 期限切れの項目を掃除する(メモリが増え続けないように)
	if len(l.items) > 10000 {
		for k, b := range l.items {
			if now.After(b.resetAt) {
				delete(l.items, k)
			}
		}
	}
	b := l.items[key]
	if b == nil || now.After(b.resetAt) {
		b = &bucket{resetAt: now.Add(l.window)}
		l.items[key] = b
	}
	b.count++
	return b.count > l.limit, int(time.Until(b.resetAt).Seconds()) + 1
}

func reject(c *gin.Context, retryAfter int) {
	c.Header("Retry-After", strconv.Itoa(retryAfter))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error": "操作の回数が多すぎます。しばらくしてからお試しください。",
		"code":  "RATE_LIMITED",
	})
}

// RateLimitPerUser は、ログイン中のユーザーごとに「window内にlimit回まで」へ制限する。
// Gemini・外部の商品検索APIなど、1回ごとに費用や外部の利用枠を使うAPIの乱用防止用。
// AuthMiddleware の後ろに置くこと(ユーザーIDで数える)。
func RateLimitPerUser(limit int, window time.Duration) gin.HandlerFunc {
	l := newKeyedLimiter(limit, window)
	return func(c *gin.Context) {
		userID, ok := CurrentUserID(c)
		if !ok {
			c.Next()
			return
		}
		if over, retry := l.hit(strconv.FormatUint(uint64(userID), 10)); over {
			reject(c, retry)
			return
		}
		c.Next()
	}
}

// RateLimitPerIP は、リクエスト元のIPごとに制限する。未ログインでも呼べる公開APIの乱用防止用。
// IPは偽装されうる値なので、あくまで粗い制限(ログイン後の制限は RateLimitPerUser が担う)。
func RateLimitPerIP(limit int, window time.Duration) gin.HandlerFunc {
	l := newKeyedLimiter(limit, window)
	return func(c *gin.Context) {
		if over, retry := l.hit(RequestIP(c)); over {
			reject(c, retry)
			return
		}
		c.Next()
	}
}

// RateLimitWritesPerUser は、ログイン中のユーザーごとに、状態を変える操作(GET/HEAD/OPTIONS以外)だけを制限する。
func RateLimitWritesPerUser(limit int, window time.Duration) gin.HandlerFunc {
	l := newKeyedLimiter(limit, window)
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		userID, ok := CurrentUserID(c)
		if !ok {
			c.Next()
			return
		}
		if over, retry := l.hit(strconv.FormatUint(uint64(userID), 10)); over {
			reject(c, retry)
			return
		}
		c.Next()
	}
}
