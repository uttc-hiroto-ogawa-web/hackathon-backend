package usecase

import (
	"fmt"
	"strings"
	"time"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/secure"
	"hackathon-backend/util"
)

// RegisterInput は新規登録(プロフィール作成)の入力。
// EmailとProviderはクライアント入力ではなく、検証済みFirebaseトークンから取り出した値を渡すこと。
type RegisterInput struct {
	FirebaseUID string
	Email       string
	Provider    string // サインインに使った方法("password" / "google.com" など)。参考情報で、判定には使わない
	// HasGoogle は、このFirebaseユーザーにGoogle認証が紐づいているか(検証済みトークンから判定した値)。
	// Google認証のメールアドレスはGoogleが検証済みの値で、ユーザーが入力したものではないため、
	// 「許可文字のみ」などの入力ルールは適用しない(RFCの長さ上限だけは全てのメールアドレスに適用する)。
	// (サインインに使った方法ではなく「アカウントにGoogleが紐づくか」で判定する。Googleのアカウントが
	// パスワードでログインしても、同じ扱いになる)
	HasGoogle bool
	AvatarURL string
	// HasPassword は、このFirebaseユーザーにメール/パスワード認証が設定済みか(検証済みトークンから判定した値)。
	// Googleで認証した場合も、パスワードの設定を登録の必須条件にする。
	HasPassword bool

	Username string
	Name     string
	Furigana string
	Age      int
	Address  string
}

// UpdateProfileInput はプロフィール更新の入力。nilの項目は変更しない。
// プロフィール画像のURLはサーバーが決める(クライアントからは受け取らない)。
type UpdateProfileInput struct {
	Username *string
	Name     *string
	Furigana *string
	Age      *int
	Address  *string
}

type UserUsecase interface {
	// Register はFirebaseで認証済みだがアプリDBに未登録のユーザーを新規登録する。
	Register(in RegisterInput) (*model.User, error)
	// Login は「サインインした直後」に呼ばれ、最終ログイン/アクティブ時刻を更新する。
	// 未登録なら ErrUserNotRegistered。
	Login(firebaseUID string) (*model.User, error)
	// GetBySession は既存セッションでのプロフィール取得。非アクティブ超過なら ErrSessionTimeout。
	GetBySession(firebaseUID string, timeout time.Duration) (*model.User, error)
	GetProfile(userID uint) (*model.User, error)
	GetPublicProfile(userID uint) (*model.PublicUser, error)
	UpdateProfile(userID uint, in UpdateProfileInput) (*model.User, error)
	Touch(userID uint) error
	// SetAvatar はプロフィール画像をアップロード(新規登録・変更)する。
	SetAvatar(userID uint, data []byte) (*model.User, error)
	RemoveAvatar(userID uint) (*model.User, error)
	GetAvatar(userID uint) (*model.UserAvatar, error)
}

type userUsecase struct {
	userDAO dao.UserDAO
}

func NewUserUsecase(userDAO dao.UserDAO) UserUsecase {
	return &userUsecase{userDAO: userDAO}
}

func (u *userUsecase) Register(in RegisterInput) (*model.User, error) {
	if in.FirebaseUID == "" {
		return nil, invalid("firebase_uid", "firebase uid is required")
	}

	// Googleでサインインした場合も、パスワードが未設定なら登録させない(フロントを迂回されても拒否する)。
	if !in.HasPassword {
		return nil, invalid("password", "パスワードの設定が必要です。パスワードを設定してから登録してください。")
	}

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" {
		return nil, invalid("email", "メールアドレスを取得できませんでした。別の方法でログインしてください。")
	}
	if !util.IsValidEmailFormat(email) {
		return nil, invalid("email", "メールアドレスの形式が正しくありません。")
	}
	// ユーザーが自分で入力したメールアドレス(=Googleが紐づかない、メール/パスワードだけのアカウント)にだけ、
	// 要件の文字種・長さを適用する。Google認証のメールアドレスは、認証済みの値をそのまま使う。
	if !in.HasGoogle && !util.IsValidEmailByPolicy(email) {
		return nil, invalid("email", "メールアドレスは半角英数字と + - * @ . のみ、254文字以内で入力してください。")
	}

	username := strings.TrimSpace(in.Username)
	name := strings.TrimSpace(in.Name)
	furigana := strings.TrimSpace(in.Furigana)
	address := strings.TrimSpace(in.Address)

	if !util.IsValidUsername(username) {
		return nil, invalid("username", "ユーザー名は半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜10文字で入力してください。")
	}
	if !util.IsValidName(name) {
		return nil, invalid("name", "名前は50文字以内で入力してください(< > & \" ' ` \\ と、見えない文字・制御文字は使用できません)。")
	}
	if !util.IsValidFurigana(furigana) {
		return nil, invalid("furigana", "フリガナは全角カタカナ(姓名の間の空白可)で50文字以内で入力してください。")
	}
	if !util.IsValidAge(in.Age) {
		return nil, invalid("age", "年齢は10〜150の数値で入力してください。")
	}
	if !util.IsValidAddress(address) {
		return nil, invalid("address", "住所は半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜50文字で入力してください。")
	}

	// 「既にアカウントがあるか」は、このFirebaseユーザーのプロフィールが登録済みか(usersに行があるか)で判断する。
	// メールアドレスがDBにあるかどうかでは判断しない。メールアドレスの一意性はFirebase Authentication
	// (1メールアドレス=1アカウント)が保証しており、過去のテストデータや作り直したFirebaseアカウントの
	// 古い行が残っていても、新しいアカウントの登録を妨げないようにするため。
	existing, err := u.userDAO.FindByFirebaseUID(in.FirebaseUID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.IsDeleted() {
			// 以前使っていたアカウント。二重登録はさせず、復旧(restore)へ誘導する
			return nil, ErrAccountDeleted
		}
		return nil, ErrAlreadyRegistered
	}

	// Googleのプロフィール画像URL。https以外や不正な値は保存しない(登録自体は止めない)。
	avatarURL := strings.TrimSpace(in.AvatarURL)
	if !util.IsValidAvatarURL(avatarURL) {
		avatarURL = ""
	}

	user := &model.User{
		FirebaseUID: in.FirebaseUID,
		// 個人情報は、DBへ保存するときに自動で暗号化される(secure.Text / secure.Int)
		Email:     secure.Text(email),
		Username:  secure.Text(username),
		Name:      secure.Text(name),
		Furigana:  secure.Text(furigana),
		Age:       secure.Int(in.Age),
		Address:   secure.Text(address),
		AvatarURL: avatarURL,
	}
	if err := u.userDAO.Create(user); err != nil {
		// 同じユーザーによる同時リクエストで、firebase_uidの一意制約に当たった場合
		if isDuplicateKeyError(err) {
			return nil, ErrAlreadyRegistered
		}
		return nil, err
	}
	if err := u.userDAO.UpdateLastLogin(user.ID); err != nil {
		return nil, err
	}
	return user, nil
}

func (u *userUsecase) Login(firebaseUID string) (*model.User, error) {
	user, err := u.userDAO.FindByFirebaseUID(firebaseUID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotRegistered
	}
	if user.IsDeleted() {
		return nil, ErrAccountDeleted
	}
	if user.IsSuspended() {
		return nil, ErrAccountSuspended
	}
	if err := u.userDAO.UpdateLastLogin(user.ID); err != nil {
		return nil, err
	}
	return user, nil
}

func (u *userUsecase) GetBySession(firebaseUID string, timeout time.Duration) (*model.User, error) {
	user, err := u.userDAO.FindByFirebaseUID(firebaseUID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotRegistered
	}
	if user.IsDeleted() {
		return nil, ErrAccountDeleted
	}
	if user.IsSuspended() {
		return nil, ErrAccountSuspended
	}
	if user.LastActiveAt != nil && time.Since(*user.LastActiveAt) > timeout {
		return nil, ErrSessionTimeout
	}
	_ = u.userDAO.UpdateLastActive(user.ID)
	return user, nil
}

func (u *userUsecase) GetProfile(userID uint) (*model.User, error) {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotFound
	}
	return user, nil
}

func (u *userUsecase) GetPublicProfile(userID uint) (*model.PublicUser, error) {
	user, err := u.GetProfile(userID)
	if err != nil {
		return nil, err
	}
	pub := user.ToPublic()
	return &pub, nil
}

func (u *userUsecase) UpdateProfile(userID uint, in UpdateProfileInput) (*model.User, error) {
	user, err := u.GetProfile(userID)
	if err != nil {
		return nil, err
	}

	if in.Username != nil {
		username := strings.TrimSpace(*in.Username)
		if !util.IsValidUsername(username) {
			return nil, invalid("username", "ユーザー名は半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜10文字で入力してください。")
		}
		user.Username = secure.Text(username)
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if !util.IsValidName(name) {
			return nil, invalid("name", "名前は50文字以内で入力してください(< > & \" ' ` \\ と、見えない文字・制御文字は使用できません)。")
		}
		user.Name = secure.Text(name)
	}
	if in.Furigana != nil {
		furigana := strings.TrimSpace(*in.Furigana)
		if !util.IsValidFurigana(furigana) {
			return nil, invalid("furigana", "フリガナは全角カタカナ(姓名の間の空白可)で50文字以内で入力してください。")
		}
		user.Furigana = secure.Text(furigana)
	}
	if in.Age != nil {
		if !util.IsValidAge(*in.Age) {
			return nil, invalid("age", "年齢は10〜150の数値で入力してください。")
		}
		user.Age = secure.Int(*in.Age)
	}
	if in.Address != nil {
		address := strings.TrimSpace(*in.Address)
		if !util.IsValidAddress(address) {
			return nil, invalid("address", "住所は半角英数字・ひらがな・カタカナ・漢字と + - * @ のみ、1〜50文字で入力してください。")
		}
		user.Address = secure.Text(address)
	}
	if err := u.userDAO.Update(user); err != nil {
		return nil, err
	}
	return user, nil
}

func (u *userUsecase) SetAvatar(userID uint, data []byte) (*model.User, error) {
	if _, err := u.GetProfile(userID); err != nil {
		return nil, err
	}
	mime, err := DetectImage(data)
	if err != nil {
		return nil, err
	}
	// ?v= で更新時刻を付け、画像を変更したときにブラウザのキャッシュが使われないようにする
	url := fmt.Sprintf("/api/profiles/%d/avatar?v=%d", userID, time.Now().Unix())
	if err := u.userDAO.SaveAvatar(userID, &model.UserAvatar{MimeType: mime, Data: data}, url); err != nil {
		return nil, err
	}
	return u.GetProfile(userID)
}

func (u *userUsecase) RemoveAvatar(userID uint) (*model.User, error) {
	if _, err := u.GetProfile(userID); err != nil {
		return nil, err
	}
	if err := u.userDAO.DeleteAvatar(userID); err != nil {
		return nil, err
	}
	return u.GetProfile(userID)
}

func (u *userUsecase) GetAvatar(userID uint) (*model.UserAvatar, error) {
	if owner, err := u.userDAO.FindByID(userID); err != nil {
		return nil, err
	} else if owner == nil || owner.IsDeleted() {
		// 退会したユーザーのプロフィール画像は公開しない
		return nil, ErrUserNotFound
	}
	avatar, err := u.userDAO.FindAvatar(userID)
	if err != nil {
		return nil, err
	}
	if avatar == nil {
		return nil, ErrUserNotFound
	}
	return avatar, nil
}

func (u *userUsecase) Touch(userID uint) error {
	return u.userDAO.UpdateLastActive(userID)
}

// isDuplicateKeyError はMySQLの一意制約違反(Error 1062)かどうかを判定する。
func isDuplicateKeyError(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "Error 1062") ||
		strings.Contains(err.Error(), "Duplicate entry"))
}
