package controller

import (
	"net/http"
	"time"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type UserController struct {
	userUsecase usecase.UserUsecase
	timeout     time.Duration
}

func NewUserController(userUsecase usecase.UserUsecase, sessionTimeout time.Duration) *UserController {
	return &UserController{userUsecase: userUsecase, timeout: sessionTimeout}
}

type registerRequest struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Furigana string `json:"furigana"`
	Age      int    `json:"age"`
	Address  string `json:"address"`
}

// Register は新規登録API。Firebaseで認証済み(Googleまたはメール/パスワード)で
// アプリDBに未登録のユーザーが、プロフィールを入力して登録する。
// メールアドレスはクライアントの入力ではなく、検証済みトークンの値を使う。
func (ctl *UserController) Register(c *gin.Context) {
	token, ok := middleware.CurrentFirebaseToken(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}

	// IDトークンの firebase.identities に "email" があれば、メール/パスワード認証が設定済み。
	// (Googleでサインインしたユーザーが、パスワードを追加リンクした後はここに現れる)
	_, hasPassword := token.Firebase.Identities["email"]
	// Google認証が紐づいているか。メールアドレスの入力ルールを適用するかの判定に使う。
	_, hasGoogle := token.Firebase.Identities["google.com"]

	email, _ := token.Claims["email"].(string)
	picture, _ := token.Claims["picture"].(string)

	user, err := ctl.userUsecase.Register(usecase.RegisterInput{
		FirebaseUID: token.UID,
		Email:       email,
		Provider:    token.Firebase.SignInProvider,
		AvatarURL:   picture,
		HasPassword: hasPassword,
		HasGoogle:   hasGoogle,
		Username:    req.Username,
		Name:        req.Name,
		Furigana:    req.Furigana,
		Age:         req.Age,
		Address:     req.Address,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusCreated, user)
}

// Login はサインイン直後にフロントエンドが1回呼ぶAPI。最終ログイン/アクティブ時刻を更新して、
// プロフィールを返す。未登録なら 404 + code=USER_NOT_REGISTERED を返し、フロントは新規登録画面へ誘導する。
func (ctl *UserController) Login(c *gin.Context) {
	token, ok := middleware.CurrentFirebaseToken(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	user, err := ctl.userUsecase.Login(token.UID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, user)
}

// GetMe は既存セッションでの自分のプロフィール取得(ページ再読み込み時など)。
// 非アクティブ時間が上限を超えていれば 401 + code=SESSION_TIMEOUT。
func (ctl *UserController) GetMe(c *gin.Context) {
	token, ok := middleware.CurrentFirebaseToken(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	user, err := ctl.userUsecase.GetBySession(token.UID, ctl.timeout)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, user)
}

// Heartbeat は画面操作が続いている間、フロントエンドが定期的に呼んで最終アクティブ時刻を延長する。
// (AuthMiddlewareが最終アクティブ時刻を更新するため、ここでは何もしない)
func (ctl *UserController) Heartbeat(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// GetPublicProfile は他ユーザーの公開プロフィール(ユーザー名のみ)を返す。DMの相手表示に使う。
func (ctl *UserController) GetPublicProfile(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	pub, err := ctl.userUsecase.GetPublicProfile(id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, pub)
}

type updateProfileRequest struct {
	Name      *string `json:"name"`
	Furigana  *string `json:"furigana"`
	Age       *int    `json:"age"`
	Address   *string `json:"address"`
	AvatarURL *string `json:"avatar_url"`
}

// UpdateMe はプロフィールの更新を行う(指定された項目のみ)。
func (ctl *UserController) UpdateMe(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}

	var req updateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}

	user, err := ctl.userUsecase.UpdateProfile(userID, usecase.UpdateProfileInput{
		Name:      req.Name,
		Furigana:  req.Furigana,
		Age:       req.Age,
		Address:   req.Address,
		AvatarURL: req.AvatarURL,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, user)
}
