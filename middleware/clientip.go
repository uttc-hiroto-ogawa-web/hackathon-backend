package middleware

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"
)

// RequestIP は、リクエスト元のIPアドレス(監査ログ・IPごとの回数制限用)。
// Cloud Runでは X-Forwarded-For の「末尾」にGoogleのフロントエンドが接続元のIPを付け足す。先頭側はクライアントが
// 自由に書き換えられるので、末尾の(公開された)IPを使う。それが無ければ gin の判定にフォールバックする。
// 偽装されうる値なので、認可には使わず、ログと粗い制限にだけ使う。
func RequestIP(c *gin.Context) string {
	if xff := c.GetHeader("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			ip := net.ParseIP(strings.TrimSpace(parts[i]))
			if ip != nil && !ip.IsPrivate() && !ip.IsLoopback() {
				return ip.String()
			}
		}
	}
	return c.ClientIP()
}
