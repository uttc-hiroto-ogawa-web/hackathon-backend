package usecase

import (
	"strings"
	"unicode/utf8"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/util"
)

const maxMessageRunes = 1000

type MessageUsecase interface {
	SendMessage(senderID, receiverID uint, productID *uint, content string) (*model.Message, error)
	GetConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error)
	ListConversations(userID uint) ([]dao.ConversationSummary, error)
	MarkConversationRead(receiverID, senderID uint) error
}

type messageUsecase struct {
	messageDAO dao.MessageDAO
	userDAO    dao.UserDAO
	productDAO dao.ProductDAO
}

func NewMessageUsecase(messageDAO dao.MessageDAO, userDAO dao.UserDAO, productDAO dao.ProductDAO) MessageUsecase {
	return &messageUsecase{messageDAO: messageDAO, userDAO: userDAO, productDAO: productDAO}
}

func (u *messageUsecase) SendMessage(senderID, receiverID uint, productID *uint, content string) (*model.Message, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, invalid("content", "メッセージを入力してください。")
	}
	if utf8.RuneCountInString(content) > maxMessageRunes {
		return nil, invalid("content", "メッセージは1000文字以内で入力してください。")
	}
	if senderID == receiverID {
		return nil, invalid("receiver_id", "自分自身にメッセージは送れません。")
	}

	receiver, err := u.userDAO.FindByID(receiverID)
	if err != nil {
		return nil, err
	}
	if receiver == nil {
		return nil, ErrUserNotFound
	}
	if receiver.IsDeleted() {
		return nil, invalid("receiver_id", "退会済みのユーザーにはメッセージを送れません。")
	}

	if productID != nil {
		product, err := u.productDAO.FindByID(*productID)
		if err != nil {
			return nil, err
		}
		if product == nil {
			return nil, ErrProductNotFound
		}
		// 商品への問い合わせは「出品者と、その相手」の間でのみ紐づけられる(無関係な商品を紐づけさせない)
		if product.SellerID != senderID && product.SellerID != receiverID {
			return nil, invalid("product_id", "この商品に関するメッセージは送れません。")
		}
	}

	message := &model.Message{
		ProductID:  productID,
		SenderID:   senderID,
		ReceiverID: receiverID,
		Content:    util.SanitizeText(content),
	}
	if err := u.messageDAO.Create(message); err != nil {
		return nil, err
	}
	return message, nil
}

func (u *messageUsecase) GetConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error) {
	return u.messageDAO.FindConversation(userA, userB, page, limit)
}

func (u *messageUsecase) ListConversations(userID uint) ([]dao.ConversationSummary, error) {
	return u.messageDAO.ListConversationPartners(userID)
}

func (u *messageUsecase) MarkConversationRead(receiverID, senderID uint) error {
	return u.messageDAO.MarkConversationRead(receiverID, senderID)
}
