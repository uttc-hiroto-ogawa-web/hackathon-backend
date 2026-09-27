package controller

import (
	"net/http"
	"strconv"

	"flea-market-app/backend/middleware"
	"flea-market-app/backend/usecase"

	"github.com/gin-gonic/gin"
)

type PurchaseController struct {
	purchaseUsecase usecase.PurchaseUsecase
}

func NewPurchaseController(purchaseUsecase usecase.PurchaseUsecase) *PurchaseController {
	return &PurchaseController{purchaseUsecase: purchaseUsecase}
}

type purchaseRequest struct {
	ShippingAddress string `json:"shipping_address"`
}

// PurchaseProduct は購入確定API(決済API連携は行わず、購入レコードの作成と在庫状態の更新のみ行う)。
func (ctl *PurchaseController) PurchaseProduct(c *gin.Context) {
	buyerID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	productID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}

	var req purchaseRequest
	_ = c.ShouldBindJSON(&req)

	purchase, err := ctl.purchaseUsecase.PurchaseProduct(buyerID, productID, req.ShippingAddress)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusCreated, purchase)
}

// ListMyPurchases はログインユーザーの購入履歴一覧を返す。
func (ctl *PurchaseController) ListMyPurchases(c *gin.Context) {
	buyerID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	purchases, total, err := ctl.purchaseUsecase.ListPurchaseHistory(buyerID, page, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": purchases, "total": total, "page": page, "limit": limit})
}
