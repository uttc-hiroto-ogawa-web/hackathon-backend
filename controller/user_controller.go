package controller

import (
	"net/http"

	"flea-market-app/backend/middleware"
	"flea-market-app/backend/usecase"

	firebaseauth "firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
)

type UserController struct {
	userUsecase usecase.UserUsecase
	authClient  *firebaseauth.Client
}

func NewUserController(userUsecase usecase.UserUsecase, authClient *firebaseauth.Client) *UserController {
	return &UserController{userUsecase: userUsecase, authClient: authClient}
}

type syncUserRequest struct {
	// フロントエンドから追加のプロフィール情報(表示名など)を上書きしたい場合に使う。
	// 未指定の場合はFirebaseトークンのクレーム(name, picture)を使用する。
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// SyncUser はフロントエンドでのFirebaseログイン完了後に呼ばれ、
// アプリDB上にユーザーレコードが無ければ作成し、あれば最終ログイン日時を更新する。
func (ctl *UserController) SyncUser(c *gin.Context) {
	idToken, ok := extractBearerToken(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing bearer token"})
		return
	}

	token, err := ctl.authClient.VerifyIDToken(c.Request.Context(), idToken)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid firebase token"})
		return
	}

	var req syncUserRequest
	_ = c.ShouldBindJSON(&req)

	email, _ := token.Claims["email"].(string)
	name, _ := token.Claims["name"].(string)
	picture, _ := token.Claims["picture"].(string)

	if req.Name != "" {
		name = req.Name
	}
	if req.AvatarURL != "" {
		picture = req.AvatarURL
	}

	user, err := ctl.userUsecase.SyncFromFirebase(token.UID, email, name, picture)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, user)
}

// GetMe は認証済みユーザー自身のプロフィールを返す。
func (ctl *UserController) GetMe(c *gin.Context) {
	userID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	user, err := ctl.userUsecase.GetProfile(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, user)
}

type updateProfileRequest struct {
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// UpdateMe は表示名・アバターの更新を行う。
func (ctl *UserController) UpdateMe(c *gin.Context) {
	userID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req updateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	user, err := ctl.userUsecase.UpdateProfile(userID, req.Name, req.AvatarURL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, user)
}
