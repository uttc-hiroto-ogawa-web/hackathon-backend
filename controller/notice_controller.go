package controller

import (
	"net/http"

	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

// NoticeController は、利用者が自分宛ての運営からのお知らせを見る・既読にするAPI。
type NoticeController struct {
	notices usecase.NoticeUsecase
}

func NewNoticeController(notices usecase.NoticeUsecase) *NoticeController {
	return &NoticeController{notices: notices}
}

func (ctl *NoticeController) ListMine(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	page, limit := parsePaging(c, 20)
	items, total, err := ctl.notices.ListMine(userID, page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	list(c, items, total, page, limit)
}

func (ctl *NoticeController) MarkRead(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid notice id"})
		return
	}
	if err := ctl.notices.MarkRead(userID, id); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (ctl *NoticeController) MarkAllRead(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	if err := ctl.notices.MarkAllRead(userID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
