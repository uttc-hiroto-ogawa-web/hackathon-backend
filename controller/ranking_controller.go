package controller

import (
	"net/http"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type RankingController struct {
	rankingUsecase usecase.RankingUsecase
}

func NewRankingController(u usecase.RankingUsecase) *RankingController {
	return &RankingController{rankingUsecase: u}
}

// GetRankings は人気ランキングを返す。未ログインでも閲覧できる公開API。
// GET /api/rankings?type=views(既定。アクセス数)|likes(いいね数)
func (ctl *RankingController) GetRankings(c *gin.Context) {
	kind := c.DefaultQuery("type", "views")
	result, err := ctl.rankingUsecase.Get(kind)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=30")
	c.JSON(http.StatusOK, result)
}

// RecordView は、ログイン済みユーザーが商品詳細ページを開いたことを記録する。
// 出品者本人などは数えない(その場合も204)。
func (ctl *RankingController) RecordView(c *gin.Context) {
	userID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	productID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	if err := ctl.rankingUsecase.RecordView(userID, productID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
