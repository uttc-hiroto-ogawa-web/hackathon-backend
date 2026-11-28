package middleware

import (
	"errors"
	"log"
	"net/http"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

const ctxKeyAdminRole = "adminRole"

// AdminRequired は、管理者権限(管理運用者・管理閲覧者のどちらか)を持つユーザーだけを通す。AuthMiddleware の後ろに置く。
// 権限は、リクエストのたびにDBで確認する(権限を外した直後から効かせるため。トークンや画面側の表示は信用しない)。
func AdminRequired(lookup func(userID uint) (string, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := CurrentUserID(c)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized", "code": CodeInvalidToken})
			return
		}
		role, err := lookup(userID)
		if err != nil {
			log.Printf("[admin] failed to look up role: %v", err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to check permission"})
			return
		}
		if role == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "この操作を行う権限がありません。", "code": "ADMIN_ONLY"})
			return
		}
		c.Set(ctxKeyAdminRole, role)
		c.Next()
	}
}

// OperatorRequired は、管理運用者(全権限)だけを通す。管理閲覧者は閲覧だけ。AdminRequired の後ろに置く。
func OperatorRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		if CurrentAdminRole(c) != model.RoleOperator {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "この操作は、管理運用者だけが行えます。",
				"code":  "ADMIN_ONLY",
			})
			return
		}
		c.Next()
	}
}

// CurrentAdminRole は、リクエストしている管理者の権限(operator / viewer)。管理者でなければ空。
func CurrentAdminRole(c *gin.Context) string {
	v, _ := c.Get(ctxKeyAdminRole)
	role, _ := v.(string)
	return role
}

// HeaderAdminSession は、メールコードの確認後に発行された、管理画面のセッションのトークンを運ぶヘッダー。
const HeaderAdminSession = "X-Admin-Session"

// CodeAdminMFARequired は、管理画面のメール認証が必要なときのエラーコード。
const CodeAdminMFARequired = "ADMIN_MFA_REQUIRED"

// CodeReauthRequired は、重要な操作の直前の再ログインが必要なときのエラーコード。
const CodeReauthRequired = "REAUTH_REQUIRED"

// AdminSessionRequired は、メールコードの確認を終えた管理画面のセッションを持つリクエストだけを通す(多要素認証の2要素目)。
// 1要素目はFirebaseのパスワードログイン(AuthMiddleware)。AdminRequired の後ろに置く。
// check は、(ユーザーID, トークン)が有効なセッションかを確認する(無効なら error)。
func AdminSessionRequired(check func(userID uint, token string) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := CurrentUserID(c)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized", "code": CodeInvalidToken})
			return
		}
		token := c.GetHeader(HeaderAdminSession)
		if err := check(userID, token); err != nil {
			if errors.Is(err, usecase.ErrAdminMFARequired) {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
					"error": "管理画面のメール認証が必要です。", "code": CodeAdminMFARequired,
				})
				return
			}
			log.Printf("[admin] failed to check session: %v", err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to check session"})
			return
		}
		c.Set(ctxKeyAdminSessionToken, token)
		c.Next()
	}
}

const ctxKeyAdminSessionToken = "adminSessionToken"

// CurrentAdminSessionToken は、リクエストの管理画面のセッショントークン。
func CurrentAdminSessionToken(c *gin.Context) string {
	v, _ := c.Get(ctxKeyAdminSessionToken)
	s, _ := v.(string)
	return s
}

// RecentLoginRequired は、重要な操作(権限変更・退会・メッセージ本文の表示など)の直前に、パスワードで再ログインしていることを求める。
// Firebaseの IDトークンの auth_time(最後にパスワードなどで認証した時刻)が window 以内であること。
// フロントエンドは、このエラー(REAUTH_REQUIRED)を受けたらパスワードを再入力させ、IDトークンを更新して同じ操作をやり直す。
func RecentLoginRequired(window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := CurrentFirebaseToken(c)
		if !ok || token.AuthTime <= 0 || time.Since(time.Unix(token.AuthTime, 0)) > window {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "重要な操作です。パスワードを入力して、もう一度ログインしてください。",
				"code":  CodeReauthRequired,
			})
			return
		}
		c.Next()
	}
}
