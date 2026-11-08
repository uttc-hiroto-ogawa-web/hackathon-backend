package controller

import (
	"net/http"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type AccountController struct {
	accountUsecase usecase.AccountUsecase
}

func NewAccountController(accountUsecase usecase.AccountUsecase) *AccountController {
	return &AccountController{accountUsecase: accountUsecase}
}

// DeleteMe は退会(DELETE /api/users/me)。ログイン中の本人のアカウントだけが対象で、
// 対象のIDはリクエストからは受け取らない(他人のアカウントは削除できない)。
func (ctl *AccountController) DeleteMe(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	if err := ctl.accountUsecase.DeleteAccount(userID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// Restore は退会済みアカウントの復旧(POST /api/users/restore)。
// 退会中はAPIが使えないため、Firebaseのトークンだけで認証する(復旧できるのは、そのトークンの本人のアカウントのみ)。
func (ctl *AccountController) Restore(c *gin.Context) {
	token, ok := middleware.CurrentFirebaseToken(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	user, err := ctl.accountUsecase.Restore(token.UID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, user)
}
