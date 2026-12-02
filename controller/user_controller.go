package controller

import (
	"net/http"
	"time"

	"hackathon-backend/middleware"
	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type UserController struct {
	userUsecase usecase.UserUsecase
	timeout     time.Duration
	roleLookup  func(userID uint) (string, error)
}

// WithRoleLookup は、ログイン・自分の情報の応答に管理者権限(admin_role)を含めるための設定。
// この値は管理画面の表示切り替えにだけ使う。サーバー側の権限確認は、各APIが毎回DBで行う。
func (ctl *UserController) WithRoleLookup(f func(userID uint) (string, error)) *UserController {
	ctl.roleLookup = f
	return ctl
}

// userWithRole は、ユーザー情報に管理者権限(なければ空)を添えて返すための応答形式。
type userWithRole struct {
	*model.User
	AdminRole string `json:"admin_role"`
}

// withRole は、ログイン・自分の情報・プロフィール更新・アイコン変更など、「自分自身の情報」を返す応答すべてで使う。
// (権限が応答に無いと、画面側が管理者であることを見失い、出品・購入・いいねのボタンが出てしまう)
func (ctl *UserController) withRole(user *model.User) userWithRole {
	out := userWithRole{User: user}
	if ctl.roleLookup != nil && user != nil {
		if role, err := ctl.roleLookup(user.ID); err == nil {
			out.AdminRole = role
		}
	}
	return out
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
	c.JSON(http.StatusOK, ctl.withRole(user))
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
	c.JSON(http.StatusOK, ctl.withRole(user))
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

// updateProfileRequest にプロフィール画像は含めない(画像は PUT /users/me/avatar でアップロードする)。
type updateProfileRequest struct {
	Username *string `json:"username"`
	Name     *string `json:"name"`
	Furigana *string `json:"furigana"`
	Age      *int    `json:"age"`
	Address  *string `json:"address"`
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
		Username: req.Username,
		Name:     req.Name,
		Furigana: req.Furigana,
		Age:      req.Age,
		Address:  req.Address,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, ctl.withRole(user))
}

// UploadAvatar はプロフィール画像の登録・変更API(multipart/form-data の "image")。
func (ctl *UserController) UploadAvatar(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	image, err := readUploadedImage(c)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	if image == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "画像ファイルを選択してください。", "code": "VALIDATION_ERROR", "field": "image"})
		return
	}
	user, err := ctl.userUsecase.SetAvatar(userID, image.Data)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, ctl.withRole(user))
}

// DeleteAvatar はアップロードしたプロフィール画像を削除する。
func (ctl *UserController) DeleteAvatar(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	user, err := ctl.userUsecase.RemoveAvatar(userID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, ctl.withRole(user))
}

// GetAvatar はプロフィール画像の実体を返す(<img src>から読み込まれる公開API)。
func (ctl *UserController) GetAvatar(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	avatar, err := ctl.userUsecase.GetAvatar(id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "public, max-age=86400")
	c.Header("Cross-Origin-Resource-Policy", "cross-origin")
	c.Data(http.StatusOK, avatar.MimeType, avatar.Data)
}
