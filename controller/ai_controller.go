package controller

import (
	"errors"
	"net/http"

	"hackathon-backend/ai"
	"hackathon-backend/usecase"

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
	Title     string `json:"title" binding:"required,max=200"`
	Category  string `json:"category" binding:"max=50"`
	Condition string `json:"condition" binding:"max=50"`
	Keywords  string `json:"keywords" binding:"max=500"`
}

// GenerateDescription は商品タイトル等から商品説明文を自動生成するAPI。
func (ctl *AIController) GenerateDescription(c *gin.Context) {
	var req generateDescriptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "商品名を入力してください。", "code": "VALIDATION_ERROR"})
		return
	}

	description, err := ctl.aiUsecase.GenerateProductDescription(
		c.Request.Context(), req.Title, req.Category, req.Condition, req.Keywords,
	)
	if err != nil {
		writeAIError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"description": description})
}

type askQuestionRequest struct {
	ProductID *uint  `json:"product_id"`
	Question  string `json:"question" binding:"required,max=500"`
}

// AskQuestion は商品に関する質問にGeminiが回答するAPI。商品情報はDBから取得する
// (クライアントから商品説明を受け取らない = 任意のプロンプトを流し込まれにくくする)。
func (ctl *AIController) AskQuestion(c *gin.Context) {
	var req askQuestionRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ProductID == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "質問は500文字以内で入力してください。", "code": "VALIDATION_ERROR"})
		return
	}

	product, err := ctl.productUsecase.GetProduct(*req.ProductID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}

	answer, err := ctl.aiUsecase.AnswerQuestion(c.Request.Context(), product.Title, product.Description, req.Question)
	if err != nil {
		writeAIError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"answer": answer})
}

// AnalyzeImage は商品画像とキャプション(タイトル・説明文)の関係性をGeminiで分析するAPI。
// multipart/form-data で "image" (ファイル) と "caption" (テキスト) を受け取る。
func (ctl *AIController) AnalyzeImage(c *gin.Context) {
	caption := c.PostForm("caption")
	if len([]rune(caption)) > 2500 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "キャプションが長すぎます。", "code": "VALIDATION_ERROR"})
		return
	}

	image, err := readUploadedImage(c)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	if image == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "画像ファイルを選択してください。", "code": "VALIDATION_ERROR", "field": "image"})
		return
	}
	mimeType, err := usecase.DetectImage(image.Data)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}

	analysis, err := ctl.aiUsecase.AnalyzeImageCaptionRelation(c.Request.Context(), image.Data, mimeType, caption)
	if err != nil {
		writeAIError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"analysis": analysis})
}

type checkTitleRequest struct {
	Title string `json:"title" binding:"required,max=200"`
}

// CheckTitle は商品名が禁止対象(薬物・危険物・人権侵害など)でないかを確認する。
// 出品フォームで「不適切な商品です」を事前に表示するためのAPI。最終的な判断は出品時にもサーバーで必ず行う。
// 禁止対象なら 422 PRODUCT_PROHIBITED、問題なければ {"ok":true}。
func (ctl *AIController) CheckTitle(c *gin.Context) {
	var req checkTitleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "商品名を入力してください。", "code": "VALIDATION_ERROR", "field": "title"})
		return
	}
	if err := ctl.aiUsecase.CheckTitle(c.Request.Context(), req.Title); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// writeAIError はAI呼び出し失敗を502で返す(詳細はログのみ。APIの応答本文をクライアントへ漏らさない)。
func writeAIError(c *gin.Context, err error) {
	if err == usecase.ErrAIUnavailable || errors.Is(err, ai.ErrQuotaExceeded) {
		writeUsecaseError(c, err)
		return
	}
	logAIFailure(c, err)
	c.JSON(http.StatusBadGateway, gin.H{"error": "AIの呼び出しに失敗しました。時間をおいて再度お試しください。"})
}
