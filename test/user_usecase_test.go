package test

import (
	"errors"
	"testing"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeUserDAO はメモリ上のUserDAO。メールアドレスの一意制約は(本番のスキーマと同じく)持たない。
type fakeUserDAO struct {
	users  []*model.User
	nextID uint
}

func (f *fakeUserDAO) Create(user *model.User) error {
	f.nextID++
	user.ID = f.nextID
	f.users = append(f.users, user)
	return nil
}

func (f *fakeUserDAO) FindByFirebaseUID(uid string) (*model.User, error) {
	for _, u := range f.users {
		if u.FirebaseUID == uid {
			return u, nil
		}
	}
	return nil, nil
}

func (f *fakeUserDAO) FindByID(id uint) (*model.User, error) {
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return nil, nil
}

func (f *fakeUserDAO) Update(user *model.User) error  { return nil }
func (f *fakeUserDAO) UpdateLastLogin(id uint) error  { return nil }
func (f *fakeUserDAO) UpdateLastActive(id uint) error { return nil }
func (f *fakeUserDAO) SaveAvatar(userID uint, a *model.UserAvatar, url string) error {
	for _, u := range f.users {
		if u.ID == userID {
			u.AvatarURL = url
		}
	}
	return nil
}
func (f *fakeUserDAO) FindAvatar(userID uint) (*model.UserAvatar, error) { return nil, nil }
func (f *fakeUserDAO) DeleteAvatar(userID uint) error {
	for _, u := range f.users {
		if u.ID == userID {
			u.AvatarURL = ""
		}
	}
	return nil
}
func (f *fakeUserDAO) MarkSalesSeen(userID uint) error { return nil }
func (f *fakeUserDAO) SetDeleted(userID uint, deleted bool) error {
	for _, u := range f.users {
		if u.ID == userID {
			if deleted {
				now := time.Now()
				u.DeletedAt = &now
			} else {
				u.DeletedAt = nil
			}
		}
	}
	return nil
}

func validRegisterInput(uid, email string) usecase.RegisterInput {
	return usecase.RegisterInput{
		FirebaseUID: uid,
		Email:       email,
		Provider:    "password",
		HasPassword: true,
		Username:    "山田たろう1",
		Name:        "山田 太郎",
		Furigana:    "ヤマダタロウ",
		Age:         30,
		Address:     "東京都渋谷区道玄坂1-2-3",
	}
}

func TestRegister_Success_WithJapaneseUsernameAndAddress(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	user, err := uc.Register(validRegisterInput("uid-1", "taro@example.com"))
	require.NoError(t, err)
	assert.Equal(t, "山田たろう1", user.Username.String())
	assert.Equal(t, "東京都渋谷区道玄坂1-2-3", user.Address.String())
}

// 同じメールアドレスの古い行(過去のテストデータ等)が残っていても、別のFirebaseユーザーは登録できる。
func TestRegister_AllowsEmailUsedByStaleRow(t *testing.T) {
	dao := &fakeUserDAO{}
	require.NoError(t, dao.Create(&model.User{FirebaseUID: "old-uid", Email: "taro@example.com"}))
	uc := usecase.NewUserUsecase(dao)

	user, err := uc.Register(validRegisterInput("new-uid", "taro@example.com"))
	require.NoError(t, err)
	assert.Equal(t, "new-uid", user.FirebaseUID)
}

// 「既にアカウントがある」のはプロフィール登録済みの(同じFirebaseユーザーの)場合だけ。
func TestRegister_SameFirebaseUserTwice_ReturnsAlreadyRegistered(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	_, err := uc.Register(validRegisterInput("uid-1", "taro@example.com"))
	require.NoError(t, err)

	_, err = uc.Register(validRegisterInput("uid-1", "taro@example.com"))
	assert.True(t, errors.Is(err, usecase.ErrAlreadyRegistered))
}

func TestRegister_RejectsUnsafeCharacters(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})

	cases := map[string]func(in *usecase.RegisterInput){
		"username": func(in *usecase.RegisterInput) { in.Username = "山田<b>" },
		"address":  func(in *usecase.RegisterInput) { in.Address = "東京都';DROP TABLE users;--" },
		"age":      func(in *usecase.RegisterInput) { in.Age = 9 },
		"furigana": func(in *usecase.RegisterInput) { in.Furigana = "やまだ" },
	}
	for field, mutate := range cases {
		in := validRegisterInput("uid-"+field, "taro@example.com")
		mutate(&in)
		_, err := uc.Register(in)

		var ve *usecase.ValidationError
		require.True(t, errors.As(err, &ve), field)
		assert.Equal(t, field, ve.Field)
	}
}

// Googleでサインインしたユーザーでも、パスワード未設定のままでは登録できない。
func TestRegister_GoogleWithoutPassword_Rejected(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	in := validRegisterInput("uid-g", "taro@gmail.com")
	in.Provider = "google.com"
	in.HasPassword = false

	_, err := uc.Register(in)

	var ve *usecase.ValidationError
	require.True(t, errors.As(err, &ve))
	assert.Equal(t, "password", ve.Field)
}

func TestRegister_GoogleWithPassword_Success(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	in := validRegisterInput("uid-g", "taro_yamada@gmail.com") // Googleのメールは文字種の制限対象外
	in.Provider = "google.com"
	in.HasGoogle = true
	in.HasPassword = true

	user, err := uc.Register(in)
	require.NoError(t, err)
	assert.Equal(t, "taro_yamada@gmail.com", user.Email.String())
}

// 今回の不具合の回帰テスト: Googleが紐づくアカウントは、パスワードでサインインしている(Provider=password)
// ときでも、Google認証のメールアドレスに「許可文字のみ」の入力ルールを適用しない。
func TestRegister_GoogleLinkedAccountSignedInWithPassword_EmailPolicyNotApplied(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	in := validRegisterInput("uid-g2", "taro_yamada+shop@gmail.com") // Googleのメールは許可文字の制限対象外(_ を含む)
	in.Provider = "password"
	in.HasGoogle = true
	in.HasPassword = true

	_, err := uc.Register(in)
	require.NoError(t, err)
}

// メール/パスワードだけのアカウント(ユーザーが入力したメールアドレス)には、入力ルールを適用する。
func TestRegister_PasswordOnlyAccount_EmailPolicyApplied(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	in := validRegisterInput("uid-p", "taro_yamada@example.com") // 許可文字外(_)
	in.Provider = "password"
	in.HasGoogle = false

	_, err := uc.Register(in)

	var ve *usecase.ValidationError
	require.True(t, errors.As(err, &ve))
	assert.Equal(t, "email", ve.Field)
}

func TestRegister_DropsUnsafeAvatarURL(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	in := validRegisterInput("uid-a", "taro@example.com")
	in.AvatarURL = "javascript:alert(1)"

	user, err := uc.Register(in)
	require.NoError(t, err)
	assert.Equal(t, "", user.AvatarURL)
}

func TestRegister_FuriganaWithSpaceAndNameWithSpace(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	in := validRegisterInput("uid-f", "taro@example.com")
	in.Name = "山田 太郎"
	in.Furigana = "ヤマダ タロウ"

	_, err := uc.Register(in)
	require.NoError(t, err)
}

func TestUpdateProfile_UsernameAddressAge(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	user, err := uc.Register(validRegisterInput("uid-u", "taro@example.com"))
	require.NoError(t, err)

	username, address, age := "花子", "東京都千代田区1-1", 30
	updated, err := uc.UpdateProfile(user.ID, usecase.UpdateProfileInput{Username: &username, Address: &address, Age: &age})
	require.NoError(t, err)
	assert.Equal(t, "花子", updated.Username.String())
	assert.Equal(t, 30, int(updated.Age))

	bad := "<script>"
	_, err = uc.UpdateProfile(user.ID, usecase.UpdateProfileInput{Username: &bad})
	var ve *usecase.ValidationError
	require.True(t, errors.As(err, &ve))
	assert.Equal(t, "username", ve.Field)

	badAge := 5
	_, err = uc.UpdateProfile(user.ID, usecase.UpdateProfileInput{Age: &badAge})
	require.True(t, errors.As(err, &ve))
	assert.Equal(t, "age", ve.Field)
}

func TestSetAvatar_RejectsNonImage(t *testing.T) {
	uc := usecase.NewUserUsecase(&fakeUserDAO{})
	user, err := uc.Register(validRegisterInput("uid-v", "taro@example.com"))
	require.NoError(t, err)

	_, err = uc.SetAvatar(user.ID, []byte("<html><script>alert(1)</script></html>"))
	var ve *usecase.ValidationError
	require.True(t, errors.As(err, &ve))
	assert.Equal(t, "image", ve.Field)

	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00")
	updated, err := uc.SetAvatar(user.ID, png)
	require.NoError(t, err)
	assert.Contains(t, updated.AvatarURL, "/api/profiles/")
}
