package middleware

import (
	"net/http"
	"strings"
	"time"
	"log"

	"hackathon-backend/dao"

	firebaseauth "firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
)

const (
	ContextKeyUserID      = "userID"
	ContextKeyFirebaseUID = "firebaseUID"
)

// AuthMiddleware はAuthorizationヘッダのFirebase IDトークンを検証し、
// アプリDB上のユーザーIDをGinコンテキストへセットする。
// また「一定期間ログインがない(=非アクティブ)場合は自動ログアウトする」要件を満たすため、
// 最終アクティブ時刻をチェックし、タイムアウトを超えていれば401を返す。
func AuthMiddleware(authClient *firebaseauth.Client, userDAO dao.UserDAO, inactivityTimeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		
		if header == "" || !strings.HasPrefix(header, "Bearer ") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing or invalid Authorization header"})
			return
		}
		idToken := strings.TrimPrefix(header, "Bearer ")

		token, err := authClient.VerifyIDToken(c.Request.Context(), idToken)
		if err != nil {
			log.Printf("VerifyIDToken failed: %v", err)		//デバッグ用
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		log.Printf("VerifyIDToken succeeded")		//デバッグ用
		user, err := userDAO.FindByFirebaseUID(token.UID)
		if err != nil {
			log.Printf("FindByFirebaseUID failed: %v", err)		//デバッグ用
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
			return
		}
		if user == nil {
			// トークンは有効だがアプリDBに未登録 = /api/users/sync をまだ呼んでいない状態。
			log.Printf("No application user found for Firebase UID")	//デバッグ用
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "user not provisioned, call /api/users/sync first"})
			return
		}

		// 自動ログアウト判定: 最終アクティブ時刻からinactivityTimeoutを超えていれば拒否する。
		if user.LastActiveAt != nil && time.Since(*user.LastActiveAt) > inactivityTimeout {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "session expired due to inactivity, please login again",
				"code":  "SESSION_TIMEOUT",
			})
			return
		}

		// リクエストごとに最終アクティブ時刻を更新(ベストエフォート、失敗してもリクエストは継続)
		_ = userDAO.UpdateLastActive(user.ID)

		c.Set(ContextKeyUserID, user.ID)
		c.Set(ContextKeyFirebaseUID, token.UID)
		c.Next()
	}
}

// CurrentUserID はハンドラ内で認証済みユーザーIDを取り出すためのヘルパー。
func CurrentUserID(c *gin.Context) (uint, bool) {
	v, ok := c.Get(ContextKeyUserID)
	if !ok {
		return 0, false
	}
	id, ok := v.(uint)
	return id, ok
}
