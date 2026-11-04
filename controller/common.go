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
	switch {
	case errors.As(err, &ve):
		c.JSON(http.StatusBadRequest, gin.H{"error": ve.Message, "code": "VALIDATION_ERROR", "field": ve.Field})
	case errors.Is(err, usecase.ErrUserNotRegistered):
		c.JSON(http.StatusNotFound, gin.H{"error": "user is not registered", "code": middleware.CodeUserNotRegistered})
	case errors.Is(err, usecase.ErrAlreadyRegistered):
		c.JSON(http.StatusConflict, gin.H{"error": "user is already registered", "code": "USER_ALREADY_REGISTERED"})
	case errors.Is(err, usecase.ErrEmailTaken):
		c.JSON(http.StatusConflict, gin.H{"error": "このメールアドレスは既に登録されています。", "code": "EMAIL_ALREADY_REGISTERED", "field": "email"})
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
	case errors.Is(err, usecase.ErrAlreadyPurchased), errors.Is(err, usecase.ErrProductNotOnSale):
		c.JSON(http.StatusConflict, gin.H{"error": "product is not available for sale"})
	case errors.Is(err, usecase.ErrAIUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI機能は現在利用できません。"})
	default:
		log.Printf("[error] %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}
