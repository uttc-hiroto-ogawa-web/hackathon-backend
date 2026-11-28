package controller

import (
	"net/http"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

// AdminAuthController は、管理画面のメールコード認証(多要素認証)のAPI。
// 1要素目: Firebaseのパスワードログイン / 2要素目: 登録のメールアドレスに届くコード。
type AdminAuthController struct {
	auth          usecase.AdminAuthUsecase
	reauthMinutes int
}

func NewAdminAuthController(auth usecase.AdminAuthUsecase, reauthMinutes int) *AdminAuthController {
	return &AdminAuthController{auth: auth, reauthMinutes: reauthMinutes}
}

// Me は、ログイン中の管理者の権限と、メール認証が済んでいるかを返す(認証前でも呼べる)。
func (ctl *AdminAuthController) Me(c *gin.Context) {
	id, _ := middleware.CurrentUserID(c)
	st, err := ctl.auth.Status(id, c.GetHeader(middleware.HeaderAdminSession))
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"user_id": id, "role": middleware.CurrentAdminRole(c),
		"mfa_verified": st.Verified, "masked_email": st.MaskedEmail, "session_expires_at": st.ExpiresAt,
		"reauth_minutes": ctl.reauthMinutes,
	})
}

// SendCode は、本人の登録メールアドレスに認証コードを送る。
func (ctl *AdminAuthController) SendCode(c *gin.Context) {
	id, _ := middleware.CurrentUserID(c)
	res, err := ctl.auth.SendCode(c.Request.Context(), id, middleware.RequestIP(c))
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, res)
}

type verifyCodeRequest struct {
	Code string `json:"code"`
}

// VerifyCode は、コードを確認して、管理画面のセッションを発行する。
func (ctl *AdminAuthController) VerifyCode(c *gin.Context) {
	id, _ := middleware.CurrentUserID(c)
	var req verifyCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	res, err := ctl.auth.VerifyCode(id, req.Code, middleware.RequestIP(c))
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, res)
}

// Logout は、管理画面のセッションを失効させる。
func (ctl *AdminAuthController) Logout(c *gin.Context) {
	id, _ := middleware.CurrentUserID(c)
	if err := ctl.auth.Logout(id, c.GetHeader(middleware.HeaderAdminSession)); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
