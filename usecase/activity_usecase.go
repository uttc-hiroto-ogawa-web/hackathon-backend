package usecase

import (
	"hackathon-backend/dao"
	"hackathon-backend/model"
)

// Notifications はヘッダーのマーク表示に使う集計値。
type Notifications struct {
	UnreadMessages int64 `json:"unread_messages"` // 未読のメッセージ数(ヘッダーの「メッセージ」欄)
	NewSales       int64 `json:"new_sales"`       // マイページ未確認の、売れた商品の数(ヘッダーの「マイページ」欄)
	UnreadNotices  int64 `json:"unread_notices"`  // 未読の、運営からのお知らせの数(ヘッダーの「メッセージ」欄に、未読メッセージと合わせて表示)
}

// ActivityUsecase は出品者向けの動き(売れた商品・新着メッセージ)の集計を扱う。
type ActivityUsecase interface {
	GetNotifications(userID uint) (*Notifications, error)
	// ListSales は売れた商品の一覧。IsNew は「前回マイページで確認した後に売れたか」。
	ListSales(userID uint, search model.ProductSearch, page, limit int) ([]dao.SaleSummary, int64, error)
	MarkSalesSeen(userID uint) error
}

type activityUsecase struct {
	userDAO     dao.UserDAO
	messageDAO  dao.MessageDAO
	purchaseDAO dao.PurchaseDAO
}

func NewActivityUsecase(userDAO dao.UserDAO, messageDAO dao.MessageDAO, purchaseDAO dao.PurchaseDAO) ActivityUsecase {
	return &activityUsecase{userDAO: userDAO, messageDAO: messageDAO, purchaseDAO: purchaseDAO}
}

func (u *activityUsecase) GetNotifications(userID uint) (*Notifications, error) {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotFound
	}
	unread, err := u.messageDAO.CountUnread(userID)
	if err != nil {
		return nil, err
	}
	sales, err := u.purchaseDAO.CountSoldSince(userID, user.SalesSeenAt)
	if err != nil {
		return nil, err
	}
	return &Notifications{UnreadMessages: unread, NewSales: sales}, nil
}

func (u *activityUsecase) ListSales(userID uint, search model.ProductSearch, page, limit int) ([]dao.SaleSummary, int64, error) {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return nil, 0, err
	}
	if user == nil {
		return nil, 0, ErrUserNotFound
	}
	items, total, err := u.purchaseDAO.ListBySeller(userID, search, page, limit)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].IsNew = user.SalesSeenAt == nil || items[i].PurchasedAt.After(*user.SalesSeenAt)
	}
	return items, total, nil
}

func (u *activityUsecase) MarkSalesSeen(userID uint) error {
	return u.userDAO.MarkSalesSeen(userID)
}
