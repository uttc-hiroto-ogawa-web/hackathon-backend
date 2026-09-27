package usecase

import "hackathon-backend/model"

type UserSearchDAO interface {
	FindByName(name string) (*model.User, error)
}

type UserSearchUsecase struct {
	userDAO UserSearchDAO
}

// usecaseを生成
func NewUserSearchUsecase(userDAO UserSearchDAO) *UserSearchUsecase {
	return &UserSearchUsecase{
		userDAO: userDAO,
	}
}

// ユーザー検索
func (u *UserSearchUsecase) Search(name string) (*model.User, error) {
	return u.userDAO.FindByName(name)
}