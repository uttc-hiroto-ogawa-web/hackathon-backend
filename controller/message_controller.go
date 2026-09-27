package controller

import (
	"net/http"
	"strconv"

	"flea-market-app/backend/middleware"
	"flea-market-app/backend/usecase"

	"github.com/gin-gonic/gin"
)

type MessageController struct {
	messageUsecase usecase.MessageUsecase
}

func NewMessageController(messageUsecase usecase.MessageUsecase) *MessageController {
	return &MessageController{messageUsecase: messageUsecase}
}

type sendMessageRequest struct {
	ReceiverID uint   `json:"receiver_id" binding:"required"`
	ProductID  *uint  `json:"product_id"`
	Content    string `json:"content" binding:"required"`
}

// SendMessage はDM送信API。
func (ctl *MessageController) SendMessage(c *gin.Context) {
	senderID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req sendMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	message, err := ctl.messageUsecase.SendMessage(senderID, req.ReceiverID, req.ProductID, req.Content)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, message)
}

// ListConversations はDM相手一覧(最新メッセージ・未読数付き)を返す。
func (ctl *MessageController) ListConversations(c *gin.Context) {
	userID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	summaries, err := ctl.messageUsecase.ListConversations(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": summaries})
}

// GetConversation は特定の相手とのメッセージ履歴を返し、あわせて既読化する。
func (ctl *MessageController) GetConversation(c *gin.Context) {
	userID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	partnerID, err := parseUintParam(c, "userId")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))

	messages, total, err := ctl.messageUsecase.GetConversation(userID, partnerID, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// 自分が受信者になっているメッセージを既読にする(ベストエフォート)。
	_ = ctl.messageUsecase.MarkConversationRead(userID, partnerID)

	c.JSON(http.StatusOK, gin.H{"items": messages, "total": total, "page": page, "limit": limit})
}
