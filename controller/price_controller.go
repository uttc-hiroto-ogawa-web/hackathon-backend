package controller

import (
	"net/http"

	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type PriceController struct {
	priceUsecase usecase.PriceUsecase
}

func NewPriceController(u usecase.PriceUsecase) *PriceController {
	return &PriceController{priceUsecase: u}
}

// AnalyzeListing は出品前の価格分布を返す。multipart/form-data の "title" と "image" を受け取る。
func (ctl *PriceController) AnalyzeListing(c *gin.Context) {
	title := c.PostForm("title")
	image, err := readUploadedImage(c)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	res, err := ctl.priceUsecase.AnalyzeForListing(c.Request.Context(), title, image)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// GetProductDistribution は出品済み商品の価格分布を返す(ログイン必須。外部APIとAIを使うため)。
func (ctl *PriceController) GetProductDistribution(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	res, err := ctl.priceUsecase.GetForProduct(c.Request.Context(), id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
