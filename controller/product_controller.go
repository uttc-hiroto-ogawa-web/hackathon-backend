package controller

import (
	"errors"
	"net/http"
	"strconv"

	"flea-market-app/backend/dao"
	"flea-market-app/backend/middleware"
	"flea-market-app/backend/model"
	"flea-market-app/backend/usecase"

	"github.com/gin-gonic/gin"
)

type ProductController struct {
	productUsecase usecase.ProductUsecase
}

func NewProductController(productUsecase usecase.ProductUsecase) *ProductController {
	return &ProductController{productUsecase: productUsecase}
}

type createProductRequest struct {
	Title       string `json:"title" binding:"required,max=200"`
	Description string `json:"description"`
	Price       int    `json:"price" binding:"required,min=0"`
	Category    string `json:"category"`
	Condition   string `json:"condition"`
	ImageURL    string `json:"image_url"`
}

// CreateProduct は商品出品API。
func (ctl *ProductController) CreateProduct(c *gin.Context) {
	sellerID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	var req createProductRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	product, err := ctl.productUsecase.CreateProduct(c.Request.Context(), sellerID, usecase.CreateProductInput{
		Title:       req.Title,
		Description: req.Description,
		Price:       req.Price,
		Category:    req.Category,
		Condition:   req.Condition,
		ImageURL:    req.ImageURL,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, product)
}

// ListProducts は商品一覧取得API(カテゴリ・キーワード・ページネーション対応)。
func (ctl *ProductController) ListProducts(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	filter := dao.ProductFilter{
		Category: c.Query("category"),
		Keyword:  c.Query("keyword"),
		Status:   model.StatusOnSale, // 一覧では販売中の商品のみデフォルト表示
		Page:     page,
		Limit:    limit,
	}
	if c.Query("status") != "" {
		filter.Status = model.ProductStatus(c.Query("status"))
	}
	if sellerID := c.Query("seller_id"); sellerID != "" {
		if id, err := strconv.ParseUint(sellerID, 10, 64); err == nil {
			filter.SellerID = uint(id)
		}
	}

	products, total, err := ctl.productUsecase.ListProducts(filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"items": products,
		"total": total,
		"page":  filter.Page,
		"limit": filter.Limit,
	})
}

// GetProduct は商品詳細取得API。
func (ctl *ProductController) GetProduct(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}

	product, err := ctl.productUsecase.GetProduct(id)
	if err != nil {
		if errors.Is(err, usecase.ErrProductNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, product)
}

type updateProductRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       int    `json:"price"`
	Category    string `json:"category"`
	Condition   string `json:"condition"`
	ImageURL    string `json:"image_url"`
}

// UpdateProduct は出品者本人による商品情報の更新API。
func (ctl *ProductController) UpdateProduct(c *gin.Context) {
	sellerID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}

	var req updateProductRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	product, err := ctl.productUsecase.UpdateProduct(c.Request.Context(), id, sellerID, usecase.UpdateProductInput{
		Title:       req.Title,
		Description: req.Description,
		Price:       req.Price,
		Category:    req.Category,
		Condition:   req.Condition,
		ImageURL:    req.ImageURL,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, product)
}

// DeleteProduct は出品者本人による商品削除API。
func (ctl *ProductController) DeleteProduct(c *gin.Context) {
	sellerID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}

	if err := ctl.productUsecase.DeleteProduct(id, sellerID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// LikeProduct は商品への「いいね」登録API。
func (ctl *ProductController) LikeProduct(c *gin.Context) {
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
	if err := ctl.productUsecase.LikeProduct(userID, productID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// UnlikeProduct は商品への「いいね」解除API。
func (ctl *ProductController) UnlikeProduct(c *gin.Context) {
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
	if err := ctl.productUsecase.UnlikeProduct(userID, productID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// ListMyLikes はログインユーザーがいいねした商品ID一覧を返す。
func (ctl *ProductController) ListMyLikes(c *gin.Context) {
	userID, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	ids, err := ctl.productUsecase.ListLikedProductIDs(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"product_ids": ids})
}

func writeUsecaseError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, usecase.ErrProductNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
	case errors.Is(err, usecase.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "you do not own this resource"})
	case errors.Is(err, usecase.ErrCannotBuyOwnProduct):
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot purchase your own product"})
	case errors.Is(err, usecase.ErrAlreadyPurchased):
		c.JSON(http.StatusConflict, gin.H{"error": "product has already been purchased"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

func parseUintParam(c *gin.Context, name string) (uint, error) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(v), nil
}
