package middleware

import (
	"log"
	"net/http"
	"strings"
	"time"

	"hackathon-backend/dao"

	firebaseauth "firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
)

const (
	ContextKeyUserID        = "userID"
	ContextKeyFirebaseUID   = "firebaseUID"
	ContextKeyFirebaseToken = "firebaseToken"
)

// フロントエンドが分岐に使うエラーコード。
const (
	CodeUserNotRegistered = "USER_NOT_REGISTERED"
	CodeSessionTimeout    = "SESSION_TIMEOUT"
	CodeAccountDeleted    = "ACCOUNT_DELETED"
	CodeAccountSuspended  = "ACCOUNT_SUSPENDED"
	CodeInvalidToken      = "INVALID_TOKEN"
)

func verifyBearerToken(c *gin.Context, authClient *firebaseauth.Client) (*firebaseauth.Token, bool) {
	header := c.GetHeader("Authorization")
	if header == "" || !strings.HasPrefix(header, "Bearer ") {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
			"error": "missing or invalid Authorization header",
			"code":  CodeInvalidToken,
		})
		return nil, false
	}
	idToken := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))

	token, err := authClient.VerifyIDToken(c.Request.Context(), idToken)
	if err != nil {
		// 原因調査用(FIREBASE_PROJECT_IDの不一致、トークン期限切れ、時計ずれなど)。トークン自体はログに出さない。
		log.Printf("[auth] VerifyIDToken failed: %v", err)
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
			"error": "invalid or expired token",
			"code":  CodeInvalidToken,
		})
		return nil, false
	}
	return token, true
}

// FirebaseAuthMiddleware はFirebase IDトークンの検証だけを行う。
// アプリDBに未登録のユーザー(新規登録前)でも通す必要がある
// /api/users/register, /api/users/login, /api/users/me で使う。
func FirebaseAuthMiddleware(authClient *firebaseauth.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := verifyBearerToken(c, authClient)
		if !ok {
			return
		}
		c.Set(ContextKeyFirebaseToken, token)
		c.Set(ContextKeyFirebaseUID, token.UID)
		c.Next()
	}
}

// AuthMiddleware はFirebase IDトークンを検証し、アプリDB上のユーザーIDをGinコンテキストへセットする。
// また「一定期間ログインがない(=非アクティブ)場合は自動ログアウトする」要件を満たすため、
// 最終アクティブ時刻をチェックし、タイムアウトを超えていれば401(SESSION_TIMEOUT)を返す。
func AuthMiddleware(authClient *firebaseauth.Client, userDAO dao.UserDAO, inactivityTimeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := verifyBearerToken(c, authClient)
		if !ok {
			return
		}

		user, err := userDAO.FindByFirebaseUID(token.UID)
		if err != nil {
			log.Printf("[auth] failed to resolve user: %v", err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
			return
		}
		if user == nil {
			// トークンは有効だがアプリDBに未登録 = 新規登録(/api/users/register)がまだ済んでいない。
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "user is not registered",
				"code":  CodeUserNotRegistered,
			})
			return
		}

		// 退会済みのアカウントでは、トークンが有効でもAPIを使わせない(復旧は /api/users/restore のみ)。
		if user.DeletedAt != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "account has been deleted",
				"code":  CodeAccountDeleted,
			})
			return
		}

		// 運営により停止されているアカウントは、トークンが有効でもAPIを使わせない(停止は即座に効く)。
		if user.IsSuspended() {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "このアカウントは運営により停止されています。",
				"code":  CodeAccountSuspended,
			})
			return
		}

		// 自動ログアウト判定: 最終アクティブ時刻からinactivityTimeoutを超えていれば拒否する。
		if user.LastActiveAt != nil && time.Since(*user.LastActiveAt) > inactivityTimeout {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "session expired due to inactivity, please login again",
				"code":  CodeSessionTimeout,
			})
			return
		}

		// リクエストごとに最終アクティブ時刻を更新(ベストエフォート、失敗してもリクエストは継続)
		_ = userDAO.UpdateLastActive(user.ID)

		c.Set(ContextKeyUserID, user.ID)
		c.Set(ContextKeyFirebaseUID, token.UID)
		c.Set(ContextKeyFirebaseToken, token)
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

// CurrentFirebaseToken は検証済みのFirebaseトークンを取り出す。
func CurrentFirebaseToken(c *gin.Context) (*firebaseauth.Token, bool) {
	v, ok := c.Get(ContextKeyFirebaseToken)
	if !ok {
		return nil, false
	}
	token, ok := v.(*firebaseauth.Token)
	return token, ok
}

// OptionalAuthMiddleware は、有効なFirebaseトークンがあればアプリ上のユーザーIDをセットし、
// 無い・無効なときは、未ログインのまま通す(拒否しない)。
// 未ログイン画面(ログイン・新規登録)でも使える公開API(翻訳)で、ユーザーごとの制限に使う。
// 最終アクティブ時刻は更新せず、無操作によるタイムアウトの判定にも使わない(自動の通信で、無操作ログアウトを妨げないため)。
func OptionalAuthMiddleware(authClient *firebaseauth.Client, userDAO dao.UserDAO) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		if strings.HasPrefix(header, "Bearer ") {
			idToken := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
			if token, err := authClient.VerifyIDToken(c.Request.Context(), idToken); err == nil {
				if user, err := userDAO.FindByFirebaseUID(token.UID); err == nil && user != nil &&
					user.DeletedAt == nil && !user.IsSuspended() {
					c.Set(ContextKeyUserID, user.ID)
				}
			}
		}
		c.Next()
	}
}
