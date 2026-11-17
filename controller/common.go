package controller

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

func parseUintParam(c *gin.Context, name string) (uint, error) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(v), nil
}

// parsePaging はpage/limitクエリを読む。不正値は0になり、DAO側で既定値に丸められる。
func parsePaging(c *gin.Context, defaultLimit int) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(defaultLimit)))
	return page, limit
}

func requireUserID(c *gin.Context) (uint, bool) {
	id, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
	}
	return id, ok
}

// writeUsecaseError は業務エラーをHTTPレスポンスへ変換する。
// 想定外のエラー(DB障害など)は詳細をログにのみ残し、クライアントには汎用メッセージを返す。
func writeUsecaseError(c *gin.Context, err error) {
	var ve *usecase.ValidationError
	var pe *usecase.ProhibitedError
	switch {
	case errors.As(err, &ve):
		c.JSON(http.StatusBadRequest, gin.H{"error": ve.Message, "code": "VALIDATION_ERROR", "field": ve.Field})
	case errors.Is(err, usecase.ErrUserNotRegistered):
		c.JSON(http.StatusNotFound, gin.H{"error": "user is not registered", "code": middleware.CodeUserNotRegistered})
	case errors.Is(err, usecase.ErrAlreadyRegistered):
		c.JSON(http.StatusConflict, gin.H{"error": "user is already registered", "code": "USER_ALREADY_REGISTERED"})
	case errors.Is(err, usecase.ErrAccountDeleted):
		c.JSON(http.StatusForbidden, gin.H{"error": "このアカウントは退会済みです。", "code": middleware.CodeAccountDeleted})
	case errors.Is(err, usecase.ErrHasActiveListings):
		c.JSON(http.StatusConflict, gin.H{"error": "出品中の商品があります。先に出品を取り消してから退会してください。", "code": "HAS_ACTIVE_LISTINGS"})
	case errors.Is(err, usecase.ErrSessionTimeout):
		c.JSON(http.StatusUnauthorized, gin.H{"error": "session expired due to inactivity", "code": middleware.CodeSessionTimeout})
	case errors.Is(err, usecase.ErrUserNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
	case errors.Is(err, usecase.ErrProductNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
	case errors.Is(err, usecase.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "you do not own this resource"})
	case errors.Is(err, usecase.ErrCannotBuyOwnProduct):
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot purchase your own product"})
	case errors.Is(err, usecase.ErrAlreadyPurchased):
		c.JSON(http.StatusConflict, gin.H{"error": "この商品はすでに購入されています。", "code": "PRODUCT_ALREADY_PURCHASED"})
	case errors.Is(err, usecase.ErrProductNotOnSale):
		c.JSON(http.StatusConflict, gin.H{"error": "この商品は現在購入できません。", "code": "PRODUCT_NOT_ON_SALE"})
	case errors.Is(err, usecase.ErrProductSold):
		c.JSON(http.StatusConflict, gin.H{"error": "購入済みの商品は変更・削除できません。", "code": "PRODUCT_SOLD"})
	case errors.As(err, &pe):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":    "不適切な商品です。(" + pe.Label() + "に該当する可能性があるため、出品できません。)",
			"code":     "PRODUCT_PROHIBITED",
			"category": pe.Category,
		})
	case errors.Is(err, usecase.ErrPriceNotConfigured):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "価格の取得元が設定されていないため、価格分布を表示できません。", "code": "PRICE_NOT_CONFIGURED"})
	case errors.Is(err, usecase.ErrPriceUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "価格分布を作成できませんでした。時間をおいて再度お試しください。", "code": "PRICE_UNAVAILABLE"})
	case errors.Is(err, usecase.ErrModerationUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "現在、出品内容の審査ができません。時間をおいて再度お試しください。",
			"code":  "MODERATION_UNAVAILABLE",
		})
	case errors.Is(err, usecase.ErrAIUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI機能は現在利用できません。"})
	default:
		log.Printf("[error] %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}
