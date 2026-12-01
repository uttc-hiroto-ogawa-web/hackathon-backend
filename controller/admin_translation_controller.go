package controller

import (
	"fmt"
	"net/http"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

// AdminTranslationController は、管理画面の翻訳設定のAPI。
// 閲覧は管理者(運用者・閲覧者)、変更は管理運用者 + 直前の再ログインが必要(ルーターで設定)。
type AdminTranslationController struct {
	svc *usecase.TranslationService
}

func NewAdminTranslationController(svc *usecase.TranslationService) *AdminTranslationController {
	return &AdminTranslationController{svc: svc}
}

func badBody(c *gin.Context) {
	c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
}

// Get は、翻訳ルール・禁止ページ・確認済みの翻訳・DeepLへの反映状況。
func (ctl *AdminTranslationController) Get(c *gin.Context) {
	ov, err := ctl.svc.Overview()
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, ov)
}

type replaceRulesRequest struct {
	Rules []usecase.RuleInput `json:"rules"`
}

// ReplaceRules は、翻訳ルールの保存(全件の置き換え)。
func (ctl *AdminTranslationController) ReplaceRules(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	var req replaceRulesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badBody(c)
		return
	}
	ov, err := ctl.svc.ReplaceRules(c.Request.Context(), actor, req.Rules)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	// 操作ログには件数だけを残す(非表示語そのものはログに残さない)
	counts := map[string]int{}
	for _, r := range ov.Rules {
		counts[r.Kind]++
	}
	auditDetail(c, fmt.Sprintf("翻訳ルールを保存: 用語%d・翻訳しない語%d・非表示語%d・カスタムルール%d",
		counts["term"], counts["keep"], counts["hidden"], counts["instruction"]))
	c.JSON(http.StatusOK, ov)
}

type replacePagesRequest struct {
	Pages []string `json:"pages"`
}

// ReplacePages は、自動翻訳を禁止するページの保存(全件の置き換え)。
func (ctl *AdminTranslationController) ReplacePages(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	var req replacePagesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badBody(c)
		return
	}
	ov, err := ctl.svc.ReplacePages(actor, req.Pages)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	auditDetail(c, fmt.Sprintf("自動翻訳を禁止するページを保存: %d件", len(ov.Pages)))
	c.JSON(http.StatusOK, ov)
}

// UpsertManual は、人が確認済みの翻訳の登録(同じページ・言語・原文なら上書き)。
func (ctl *AdminTranslationController) UpsertManual(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	var req usecase.ManualInput
	if err := c.ShouldBindJSON(&req); err != nil {
		badBody(c)
		return
	}
	ov, err := ctl.svc.UpsertManual(actor, req)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	auditDetail(c, fmt.Sprintf("確認済みの翻訳を登録: ページ=%s 言語=%s", req.Scope, req.Lang))
	c.JSON(http.StatusOK, ov)
}

// DeleteManual は、確認済みの翻訳の削除。
func (ctl *AdminTranslationController) DeleteManual(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "IDが正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	ov, err := ctl.svc.DeleteManual(id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, ov)
}

// Resync は、DeepLの用語集・カスタムルールへの反映をやり直す。
func (ctl *AdminTranslationController) Resync(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	ov, err := ctl.svc.Resync(c.Request.Context(), actor)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, ov)
}
