package usecase

import (
	"errors"

	"flea-market-app/backend/dao"
	"flea-market-app/backend/model"
)

type UserUsecase interface {
	// SyncFromFirebase はFirebaseで認証済みのユーザー情報をもとに、
	// アプリDB上のUserレコードを取得または新規作成する(初回ログイン時のプロビジョニング)。
	SyncFromFirebase(firebaseUID, email, name, avatarURL string) (*model.User, error)
	GetProfile(userID uint) (*model.User, error)
	UpdateProfile(userID uint, name, avatarURL string) (*model.User, error)
}

type userUsecase struct {
	userDAO dao.UserDAO
}

func NewUserUsecase(userDAO dao.UserDAO) UserUsecase {
	return &userUsecase{userDAO: userDAO}
}

func (u *userUsecase) SyncFromFirebase(firebaseUID, email, name, avatarURL string) (*model.User, error) {
	if firebaseUID == "" {
		return nil, errors.New("firebase uid is required")
	}

	existing, err := u.userDAO.FindByFirebaseUID(firebaseUID)
	if err != nil {
		return nil, err
	}

	if existing != nil {
		if err := u.userDAO.UpdateLastLogin(existing.ID); err != nil {
			return nil, err
		}
		return existing, nil
	}

	if name == "" {
		name = "名無しユーザー"
	}

	newUser := &model.User{
		FirebaseUID: firebaseUID,
		Email:       email,
		Name:        name,
		AvatarURL:   avatarURL,
	}
	if err := u.userDAO.Create(newUser); err != nil {
		return nil, err
	}
	if err := u.userDAO.UpdateLastLogin(newUser.ID); err != nil {
		return nil, err
	}
	return newUser, nil
}

func (u *userUsecase) GetProfile(userID uint) (*model.User, error) {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errors.New("user not found")
	}
	return user, nil
}

func (u *userUsecase) UpdateProfile(userID uint, name, avatarURL string) (*model.User, error) {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errors.New("user not found")
	}

	if name != "" {
		user.Name = name
	}
	if avatarURL != "" {
		user.AvatarURL = avatarURL
	}

	if err := u.userDAO.Update(user); err != nil {
		return nil, err
	}
	return user, nil
}
