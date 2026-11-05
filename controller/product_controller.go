package controller

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type ProductController struct {
	productUsecase usecase.ProductUsecase
}

func NewProductController(productUsecase usecase.ProductUsecase) *ProductController {
	return &ProductController{productUsecase: productUsecase}
}

// createProductForm は multipart/form-data の出品フォーム。
// 値の範囲チェックはusecase層で行う(ここでは型の変換のみ)。
type createProductForm struct {
	Title       string `form:"title"`
	Description string `form:"description"`
	Price       int    `form:"price"`
	Category    string `form:"category"`
	Condition   string `form:"condition"`
}

// readUploadedImage はフォームの "image" ファイルを読み込む。未添付なら nil。
func readUploadedImage(c *gin.Context) (*usecase.ImageUpload, error) {
	header, err := c.FormFile("image")
	if err != nil {
		return nil, nil // 画像は任意
	}
	if header.Size > usecase.MaxImageBytes {
		return nil, &usecase.ValidationError{Field: "image", Message: "画像は5MB以下にしてください。"}
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, usecase.MaxImageBytes+1))
	if err != nil {
		return nil, err
	}
	return &usecase.ImageUpload{Data: data}, nil
}

// CreateProduct は商品出品API(multipart/form-data)。
func (ctl *ProductController) CreateProduct(c *gin.Context) {
	sellerID, ok := requireUserID(c)
	if !ok {
		return
	}

	var form createProductForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "入力内容の形式が正しくありません。価格は数値で入力してください。", "code": "VALIDATION_ERROR"})
		return
	}
	image, err := readUploadedImage(c)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}

	product, err := ctl.productUsecase.CreateProduct(c.Request.Context(), sellerID, usecase.CreateProductInput{
		Title:       form.Title,
		Description: form.Description,
		Price:       form.Price,
		Category:    form.Category,
		Condition:   form.Condition,
		Image:       image,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusCreated, product)
}

func respondProductList(c *gin.Context, products []model.Product, total int64, page, limit int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	c.JSON(http.StatusOK, gin.H{
		"items": products,
		"total": total,
		"page":  page,
		"limit": limit,
	})
}

// ListProducts は商品一覧取得API(カテゴリ・キーワード・ページネーション対応)。公開API。
func (ctl *ProductController) ListProducts(c *gin.Context) {
	page, limit := parsePaging(c, 20)

	// 検索キーワードの長さ上限(フロントの入力欄と同じ50文字)。LIKE検索を重くする長大な入力を弾く。
	keyword := strings.TrimSpace(c.Query("keyword"))
	if utf8.RuneCountInString(keyword) > 50 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "検索キーワードは50文字以内で入力してください。", "code": "VALIDATION_ERROR", "field": "keyword"})
		return
	}

	filter := dao.ProductFilter{
		Category: c.Query("category"),
		Keyword:  keyword,
		Status:   model.StatusOnSale, // 一覧では販売中の商品のみデフォルト表示
		Page:     page,
		Limit:    limit,
	}
	// 公開一覧で指定できるのは on_sale / sold のみ。
	if s := model.ProductStatus(c.Query("status")); s == model.StatusOnSale || s == model.StatusSold {
		filter.Status = s
	}
	if sellerID := c.Query("seller_id"); sellerID != "" {
		if id, err := strconv.ParseUint(sellerID, 10, 64); err == nil {
			filter.SellerID = uint(id)
		}
	}

	products, total, err := ctl.productUsecase.ListProducts(filter)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	respondProductList(c, products, total, page, limit)
}

// ListMyProducts はログインユーザー自身が出品した商品(売却済み・要確認も含む)を返す。
func (ctl *ProductController) ListMyProducts(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	page, limit := parsePaging(c, 20)
	products, total, err := ctl.productUsecase.ListMyProducts(userID, page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	respondProductList(c, products, total, page, limit)
}

// ListMyLikedProducts はログインユーザーが「いいね」した商品を返す。
func (ctl *ProductController) ListMyLikedProducts(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	page, limit := parsePaging(c, 20)
	products, total, err := ctl.productUsecase.ListLikedProducts(userID, page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	respondProductList(c, products, total, page, limit)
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
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, product)
}

// GetProductImage は商品画像の実体を返す(<img src>から直接読み込まれる公開API)。
func (ctl *ProductController) GetProductImage(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	image, err := ctl.productUsecase.GetProductImage(id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=86400")
	c.Header("Cross-Origin-Resource-Policy", "cross-origin")
	c.Data(http.StatusOK, image.MimeType, image.Data)
}

type updateProductRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       int    `json:"price"`
	Category    string `json:"category"`
	Condition   string `json:"condition"`
}

// UpdateProduct は出品者本人による商品情報の更新API。
func (ctl *ProductController) UpdateProduct(c *gin.Context) {
	sellerID, ok := requireUserID(c)
	if !ok {
		return
	}
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}

	var req updateProductRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}

	product, err := ctl.productUsecase.UpdateProduct(c.Request.Context(), id, sellerID, usecase.UpdateProductInput{
		Title:       req.Title,
		Description: req.Description,
		Price:       req.Price,
		Category:    req.Category,
		Condition:   req.Condition,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, product)
}

// DeleteProduct は出品者本人による商品削除API。
func (ctl *ProductController) DeleteProduct(c *gin.Context) {
	sellerID, ok := requireUserID(c)
	if !ok {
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
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	productID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	if err := ctl.productUsecase.LikeProduct(userID, productID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// UnlikeProduct は商品への「いいね」解除API。
func (ctl *ProductController) UnlikeProduct(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	productID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	if err := ctl.productUsecase.UnlikeProduct(userID, productID); err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListMyLikes はログインユーザーがいいねした商品ID一覧を返す(ハート表示用)。
func (ctl *ProductController) ListMyLikes(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	ids, err := ctl.productUsecase.ListLikedProductIDs(userID)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	if ids == nil {
		ids = []uint{}
	}
	c.JSON(http.StatusOK, gin.H{"product_ids": ids})
}
