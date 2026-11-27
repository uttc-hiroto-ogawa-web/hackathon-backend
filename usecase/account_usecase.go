package usecase

import (
	"hackathon-backend/dao"
	"hackathon-backend/model"
)

// AccountUsecase は退会(アカウント削除)と復旧を扱う。
//
// 退会は「論理削除」(users.deleted_at に時刻を入れる)で、ユーザー行・メッセージ・購入履歴・いいね・
// 売却記録は一切変更しない。そのため、
//   - 相手ユーザーからはトーク履歴・取引(マイページの「売れた商品」)が引き続き確認できる
//   - 本人の購入履歴・商品のいいね件数は変わらない
//
// 退会中のアカウントではログイン・API利用ができず、新規登録も「以前のアカウントがあります」として
// 復旧(Restore)へ誘導される(同じFirebaseアカウントで二重に登録されることはない)。
type AccountUsecase interface {
	// DeleteAccount は退会する。出品中(未売却)の商品が残っている場合は ErrHasActiveListings。
	DeleteAccount(userID uint) error
	// Restore は退会済みアカウントを復旧する。退会していないアカウントなら何もせずそのまま返す。
	Restore(firebaseUID string) (*model.User, error)
}

type accountUsecase struct {
	userDAO    dao.UserDAO
	productDAO dao.ProductDAO
}

func NewAccountUsecase(userDAO dao.UserDAO, productDAO dao.ProductDAO) AccountUsecase {
	return &accountUsecase{userDAO: userDAO, productDAO: productDAO}
}

func (u *accountUsecase) DeleteAccount(userID uint) error {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return err
	}
	if user == nil {
		return ErrUserNotFound
	}
	if user.IsDeleted() {
		return ErrAccountDeleted
	}

	// 出品中の商品を残したまま退会すると、買い手が購入できても出品者が対応できなくなるため、
	// 先に出品を取り消してもらう(売却済みの商品は取引記録として残るので対象外)。
	onSale, err := u.productDAO.CountOnSaleBySeller(userID)
	if err != nil {
		return err
	}
	if onSale > 0 {
		return ErrHasActiveListings
	}
	return u.userDAO.SetDeleted(userID, true)
}

func (u *accountUsecase) Restore(firebaseUID string) (*model.User, error) {
	user, err := u.userDAO.FindByFirebaseUID(firebaseUID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotRegistered
	}
	if user.IsDeleted() {
		// 運営が退会処理したアカウントは、利用者自身では復旧できない(運営が管理画面から戻す)
		if user.DeletedByAdmin {
			return nil, ErrWithdrawnByAdmin
		}
		if err := u.userDAO.SetDeleted(user.ID, false); err != nil {
			return nil, err
		}
		user.DeletedAt = nil
	}
	if err := u.userDAO.UpdateLastLogin(user.ID); err != nil {
		return nil, err
	}
	return user, nil
}
