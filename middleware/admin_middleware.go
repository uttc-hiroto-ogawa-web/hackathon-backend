package middleware

import (
	"log"
	"net/http"

	"hackathon-backend/model"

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
