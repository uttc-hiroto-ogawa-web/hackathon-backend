package controller

import (
	"net/http"
	"strconv"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

// maxTranslateBody は翻訳リクエストの本文の上限(バイト)。
const maxTranslateBody = 256 << 10

// TranslationController は、画面の翻訳のAPI(未ログインでも使える)。
type TranslationController struct {
	svc *usecase.TranslationService
}

func NewTranslationController(svc *usecase.TranslationService) *TranslationController {
	return &TranslationController{svc: svc}
}

// Config は、言語の一覧と、翻訳が使えるか(DeepLの設定の有無)。
func (ctl *TranslationController) Config(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, ctl.svc.Config())
}

type translateRequest struct {
	Lang  string                  `json:"lang"`
	Path  string                  `json:"path"`
	Items []usecase.TranslateItem `json:"items"`
}

// Translate は、文章を指定の言語へ翻訳して返す。
// 翻訳できなかったとき(DeepLの障害・上限など)も200で、原文を「reason」つきで返す(画面は日本語のまま使える)。
func (ctl *TranslationController) Translate(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTranslateBody)
	var req translateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	actor, authed := "ip:"+middleware.RequestIP(c), false
	if id, ok := middleware.CurrentUserID(c); ok {
		actor, authed = "u:"+strconv.FormatUint(uint64(id), 10), true
	}
	resp, err := ctl.svc.Translate(c.Request.Context(), actor, authed, req.Lang, req.Path, req.Items)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	// 翻訳結果は利用者ごとに異なりうる(非表示語・ルールの変更)ため、共有キャッシュに残さない
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, resp)
}
