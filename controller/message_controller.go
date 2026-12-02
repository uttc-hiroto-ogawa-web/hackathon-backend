package controller

import (
	"net/http"

	"hackathon-backend/audit"
	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type MessageController struct {
	messageUsecase usecase.MessageUsecase
}

func NewMessageController(messageUsecase usecase.MessageUsecase) *MessageController {
	return &MessageController{messageUsecase: messageUsecase}
}

type sendMessageRequest struct {
	ReceiverID uint   `json:"receiver_id"`
	ProductID  *uint  `json:"product_id"`
	Content    string `json:"content"`
}

// SendMessage はDM送信API。
func (ctl *MessageController) SendMessage(c *gin.Context) {
	senderID, ok := requireUserID(c)
	if !ok {
		return
	}

	var req sendMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ReceiverID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}

	message, err := ctl.messageUsecase.SendMessage(senderID, req.ReceiverID, req.ProductID, req.Content)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	// 管理画面の操作ログで、送信の操作と保存されたメッセージを1つの行にまとめるための、メッセージのID(本文は記録しない)
	c.Set(middleware.CtxKeyAuditDetail, audit.MessageRef(message.ID))
	c.JSON(http.StatusCreated, message)
}

// ListConversations はDM相手一覧(最新メッセージ・未読数付き)を返す。
func (ctl *MessageController) ListConversations(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	summaries, err := ctl.messageUsecase.ListConversations(userID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": summaries})
}

// GetConversation は特定の相手とのメッセージ履歴(直近分)を返し、あわせて既読化する。
func (ctl *MessageController) GetConversation(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	partnerID, err := parseUintParam(c, "userId")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	page, limit := parsePaging(c, 50)

	messages, total, err := ctl.messageUsecase.GetConversation(userID, partnerID, page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}

	// 自分が受信者になっているメッセージを既読にする(ベストエフォート)。
	_ = ctl.messageUsecase.MarkConversationRead(userID, partnerID)

	c.JSON(http.StatusOK, gin.H{"items": messages, "total": total, "page": page, "limit": limit})
}
