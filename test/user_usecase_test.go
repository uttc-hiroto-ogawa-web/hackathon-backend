package test

import (
	"errors"
	"testing"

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
	assert.Equal(t, "山田たろう1", user.Username)
	assert.Equal(t, "東京都渋谷区道玄坂1-2-3", user.Address)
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
	in := validRegisterInput("uid-g", "a-very-long-google-address@gmail.com") // Googleのメールは文字数・文字種の制限対象外
	in.Provider = "google.com"
	in.HasPassword = true

	user, err := uc.Register(in)
	require.NoError(t, err)
	assert.Equal(t, "a-very-long-google-address@gmail.com", user.Email)
}
