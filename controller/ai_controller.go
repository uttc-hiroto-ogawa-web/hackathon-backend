package controller

import (
	"io"
	"net/http"

	"flea-market-app/backend/usecase"

	"github.com/gin-gonic/gin"
)

type AIController struct {
	aiUsecase      usecase.AIUsecase
	productUsecase usecase.ProductUsecase
}

func NewAIController(aiUsecase usecase.AIUsecase, productUsecase usecase.ProductUsecase) *AIController {
	return &AIController{aiUsecase: aiUsecase, productUsecase: productUsecase}
}

type generateDescriptionRequest struct {
	Title     string `json:"title" binding:"required"`
	Category  string `json:"category"`
	Condition string `json:"condition"`
	Keywords  string `json:"keywords"`
}

// GenerateDescription は商品タイトル等から商品説明文を自動生成するAPI。
func (ctl *AIController) GenerateDescription(c *gin.Context) {
	var req generateDescriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	description, err := ctl.aiUsecase.GenerateProductDescription(
		c.Request.Context(), req.Title, req.Category, req.Condition, req.Keywords,
	)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to generate description: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"description": description})
}

type askQuestionRequest struct {
	ProductID           *uint  `json:"product_id"`
	ProductTitle        string `json:"product_title"`
	ProductDescription  string `json:"product_description"`
	Question            string `json:"question" binding:"required"`
}

// AskQuestion は商品に関する質問にGeminiが回答するAPI。
// product_idが指定されればDBから商品情報を取得し、未指定ならリクエストのtitle/descriptionを利用する。
func (ctl *AIController) AskQuestion(c *gin.Context) {
	var req askQuestionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	title := req.ProductTitle
	description := req.ProductDescription

	if req.ProductID != nil {
		product, err := ctl.productUsecase.GetProduct(*req.ProductID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
			return
		}
		title = product.Title
		description = product.Description
	}

	answer, err := ctl.aiUsecase.AnswerQuestion(c.Request.Context(), title, description, req.Question)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to generate answer: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"answer": answer})
}

// AnalyzeImage は商品画像とキャプション(タイトル・説明文)の関係性をGeminiで分析するAPI。
// multipart/form-data で "image" (ファイル) と "caption" (テキスト) を受け取る。
func (ctl *AIController) AnalyzeImage(c *gin.Context) {
	caption := c.PostForm("caption")

	fileHeader, err := c.FormFile("image")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "image file is required"})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to open uploaded image"})
		return
	}
	defer file.Close()

	imageBytes, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read uploaded image"})
		return
	}

	mimeType := fileHeader.Header.Get("Content-Type")
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	analysis, err := ctl.aiUsecase.AnalyzeImageCaptionRelation(c.Request.Context(), imageBytes, mimeType, caption)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to analyze image: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"analysis": analysis})
}
