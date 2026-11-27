package controller

import (
	"net/http"

	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type ActivityController struct {
	activityUsecase usecase.ActivityUsecase
	notices         usecase.NoticeUsecase
}

// WithNotices は、未読のお知らせの数をヘッダーのマークに含めるために設定する。
func (ctl *ActivityController) WithNotices(notices usecase.NoticeUsecase) *ActivityController {
	ctl.notices = notices
	return ctl
}

func NewActivityController(activityUsecase usecase.ActivityUsecase) *ActivityController {
	return &ActivityController{activityUsecase: activityUsecase}
}

// GetNotifications はヘッダーのマーク表示用(未読メッセージ数・マイページ未確認の売却数)を返す。
func (ctl *ActivityController) GetNotifications(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	n, err := ctl.activityUsecase.GetNotifications(userID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	if ctl.notices != nil {
		if unread, err := ctl.notices.CountUnread(userID); err == nil {
			n.UnreadNotices = unread
		}
	}
	c.JSON(http.StatusOK, n)
}

// ListMySales は出品者本人の「売れた商品」一覧(購入者名・配送先付き)を返す。
func (ctl *ActivityController) ListMySales(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	page, limit := parsePaging(c, 20)
	search, ok := bindProductSearch(c)
	if !ok {
		return
	}
	items, total, err := ctl.activityUsecase.ListSales(userID, search, page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "limit": limit})
}

// MarkSalesSeen はマイページで売れた商品を確認したことを記録する(ヘッダーのマークを消す)。
func (ctl *ActivityController) MarkSalesSeen(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	if err := ctl.activityUsecase.MarkSalesSeen(userID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
