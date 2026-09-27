package usecase

import (
	"errors"
	"hackathon-backend/model"
	"strings"
)

type UserRegisterDAO interface {
	Create(user *model.User) error
}

type UserRegisterUsecase struct {
	userDAO UserRegisterDAO
}

// usecaseを生成
func NewUserRegisterUsecase(userDAO UserRegisterDAO) *UserRegisterUsecase {
	return &UserRegisterUsecase{
		userDAO: userDAO,
	}
}

// ユーザー登録
func (u *UserRegisterUsecase) Register(user *model.User) error {
	if err := ValidateUser(user); err != nil {
		return err
	}
	return u.userDAO.Create(user)
}

// バリデーション
func ValidateUser(user *model.User) error {
	if strings.TrimSpace(user.Name) == "" {
		return errors.New("名前を入力してください")
	}

	if len([]rune(user.Name)) > 50 {
		return errors.New("名前は50文字以内で入力してください")
	}

	if user.Age < 20 || user.Age > 80 {
		return errors.New("年齢は20歳から80歳までで入力してください")
	}

	return nil
}
