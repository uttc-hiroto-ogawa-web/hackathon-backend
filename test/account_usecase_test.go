package test

import (
	"testing"

	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newAccountFixture(t *testing.T) (usecase.UserUsecase, usecase.AccountUsecase, *fakeProductDAO, *model.User) {
	t.Helper()
	userDAO := &fakeUserDAO{}
	productDAO := newFakeProductDAO()
	users := usecase.NewUserUsecase(userDAO)
	accounts := usecase.NewAccountUsecase(userDAO, productDAO)
	user, err := users.Register(validRegisterInput("uid-acc", "taro@example.com"))
	require.NoError(t, err)
	return users, accounts, productDAO, user
}

func TestDeleteAccount_BlocksLoginAndRegister(t *testing.T) {
	users, accounts, _, user := newAccountFixture(t)

	require.NoError(t, accounts.DeleteAccount(user.ID))

	// 退会中はログインできない
	_, err := users.Login("uid-acc")
	assert.ErrorIs(t, err, usecase.ErrAccountDeleted)
	// 新規登録は二重登録にならず、「以前のアカウントがある」扱い(復旧へ誘導)になる
	_, err = users.Register(validRegisterInput("uid-acc", "taro@example.com"))
	assert.ErrorIs(t, err, usecase.ErrAccountDeleted)
	// 二重に退会はできない
	assert.ErrorIs(t, accounts.DeleteAccount(user.ID), usecase.ErrAccountDeleted)
}

func TestRegister_AlreadyRegisteredIsRejected(t *testing.T) {
	users, _, _, _ := newAccountFixture(t)
	_, err := users.Register(validRegisterInput("uid-acc", "taro@example.com"))
	assert.ErrorIs(t, err, usecase.ErrAlreadyRegistered)
}

func TestDeleteAccount_RefusedWhileListingsRemain(t *testing.T) {
	_, accounts, productDAO, user := newAccountFixture(t)
	productDAO.products[1] = &model.Product{ID: 1, SellerID: user.ID, Status: model.StatusOnSale}

	assert.ErrorIs(t, accounts.DeleteAccount(user.ID), usecase.ErrHasActiveListings)

	// 売却済みの商品だけなら退会できる(取引の記録はそのまま残る)
	productDAO.products[1].Status = model.StatusSold
	require.NoError(t, accounts.DeleteAccount(user.ID))
	assert.Contains(t, productDAO.products, uint(1))
}

func TestRestore_ReactivatesSameAccount(t *testing.T) {
	users, accounts, _, user := newAccountFixture(t)
	require.NoError(t, accounts.DeleteAccount(user.ID))

	restored, err := accounts.Restore("uid-acc")
	require.NoError(t, err)
	assert.Equal(t, user.ID, restored.ID, "新しいアカウントではなく、元のアカウントが復旧する")

	logged, err := users.Login("uid-acc")
	require.NoError(t, err)
	assert.Equal(t, user.ID, logged.ID)

	_, err = accounts.Restore("unknown-uid")
	assert.ErrorIs(t, err, usecase.ErrUserNotRegistered)
}

func TestPublicProfile_DeletedUserHidesAvatar(t *testing.T) {
	users, accounts, _, user := newAccountFixture(t)
	_, err := users.SetAvatar(user.ID, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	require.NoError(t, err)
	require.NoError(t, accounts.DeleteAccount(user.ID))

	pub, err := users.GetPublicProfile(user.ID)
	require.NoError(t, err)
	assert.True(t, pub.IsDeleted)
	assert.Empty(t, pub.AvatarURL)
}

func TestSendMessage_ToDeletedUserIsRefused(t *testing.T) {
	userDAO := &fakeUserDAO{}
	users := usecase.NewUserUsecase(userDAO)
	accounts := usecase.NewAccountUsecase(userDAO, newFakeProductDAO())
	a, err := users.Register(validRegisterInput("uid-a", "a@example.com"))
	require.NoError(t, err)
	b, err := users.Register(validRegisterInput("uid-b", "b@example.com"))
	require.NoError(t, err)
	require.NoError(t, accounts.DeleteAccount(b.ID))

	msgs := usecase.NewMessageUsecase(nil, userDAO, newFakeProductDAO())
	_, err = msgs.SendMessage(a.ID, b.ID, nil, "こんにちは")
	var ve *usecase.ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "receiver_id", ve.Field)
}
