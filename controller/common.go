package controller

import "strings"
import "github.com/gin-gonic/gin"

// extractBearerToken は "Authorization: Bearer <token>" ヘッダからトークン文字列を取り出す。
func extractBearerToken(c *gin.Context) (string, bool) {
	header := c.GetHeader("Authorization")
	if header == "" || !strings.HasPrefix(header, "Bearer ") {
		return "", false
	}
	return strings.TrimPrefix(header, "Bearer "), true
}
