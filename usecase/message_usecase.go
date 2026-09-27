package usecase

import (
	"errors"
	"strings"

	"flea-market-app/backend/dao"
	"flea-market-app/backend/model"
	"flea-market-app/backend/util"
)

type MessageUsecase interface {
	SendMessage(senderID, receiverID uint, productID *uint, content string) (*model.Message, error)
	GetConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error)
	ListConversations(userID uint) ([]dao.ConversationSummary, error)
	MarkConversationRead(receiverID, senderID uint) error
}

type messageUsecase struct {
	messageDAO dao.MessageDAO
	userDAO    dao.UserDAO
}

func NewMessageUsecase(messageDAO dao.MessageDAO, userDAO dao.UserDAO) MessageUsecase {
	return &messageUsecase{messageDAO: messageDAO, userDAO: userDAO}
}

func (u *messageUsecase) SendMessage(senderID, receiverID uint, productID *uint, content string) (*model.Message, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, errors.New("message content is required")
	}
	if senderID == receiverID {
		return nil, errors.New("cannot send a message to yourself")
	}

	receiver, err := u.userDAO.FindByID(receiverID)
	if err != nil {
		return nil, err
	}
	if receiver == nil {
		return nil, errors.New("receiver not found")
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
