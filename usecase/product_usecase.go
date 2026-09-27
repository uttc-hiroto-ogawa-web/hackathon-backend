package usecase

import (
	"context"
	"errors"
	"log"
	"strings"

	"flea-market-app/backend/dao"
	"flea-market-app/backend/model"
	"flea-market-app/backend/util"
)

var (
	ErrProductNotFound  = errors.New("product not found")
	ErrForbidden        = errors.New("forbidden: not the owner of this resource")
	ErrProductNotOnSale = errors.New("product is not available for sale")
)

// CreateProductInput は商品出品時の入力データ。
type CreateProductInput struct {
	Title       string
	Description string
	Price       int
	Category    string
	Condition   string
	ImageURL    string
}

// UpdateProductInput は商品編集時の入力データ(空文字/0は「変更なし」として扱う)。
type UpdateProductInput struct {
	Title       string
	Description string
	Price       int
	Category    string
	Condition   string
	ImageURL    string
}

type ProductUsecase interface {
	CreateProduct(ctx context.Context, sellerID uint, input CreateProductInput) (*model.Product, error)
	GetProduct(id uint) (*model.Product, error)
	ListProducts(filter dao.ProductFilter) ([]model.Product, int64, error)
	UpdateProduct(ctx context.Context, id, sellerID uint, input UpdateProductInput) (*model.Product, error)
	DeleteProduct(id, sellerID uint) error
	LikeProduct(userID, productID uint) error
	UnlikeProduct(userID, productID uint) error
	ListLikedProductIDs(userID uint) ([]uint, error)
}

type productUsecase struct {
	productDAO dao.ProductDAO
	likeDAO    dao.LikeDAO
	aiUsecase  AIUsecase // 不適切コンテンツ自動検出に利用(nilの場合はモデレーションをスキップ)
}

func NewProductUsecase(productDAO dao.ProductDAO, likeDAO dao.LikeDAO, aiUsecase AIUsecase) ProductUsecase {
	return &productUsecase{productDAO: productDAO, likeDAO: likeDAO, aiUsecase: aiUsecase}
}

func (u *productUsecase) CreateProduct(ctx context.Context, sellerID uint, input CreateProductInput) (*model.Product, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, errors.New("title is required")
	}
	if input.Price < 0 {
		return nil, errors.New("price must not be negative")
	}

	product := &model.Product{
		SellerID:    sellerID,
		Title:       util.SanitizeText(title),
		Description: util.SanitizeText(strings.TrimSpace(input.Description)),
		Price:       input.Price,
		Category:    input.Category,
		Condition:   input.Condition,
		ImageURL:    input.ImageURL,
		Status:      model.StatusOnSale,
	}

	if err := u.productDAO.Create(product); err != nil {
		return nil, err
	}

	// 不適切コンテンツの自動検出はベストエフォート。AI APIが失敗しても出品自体は成立させる。
	u.moderateInBackground(product)

	return product, nil
}

// moderateInBackground はタイトル・説明文をGeminiでチェックし、不適切と判定されれば
// 商品を非表示(hidden)にフラグを立てる。AI APIの一時的な障害で出品機能全体を止めないよう、
// エラーはログに残すのみとする。
func (u *productUsecase) moderateInBackground(product *model.Product) {
	if u.aiUsecase == nil {
		return
	}
	go func() {
		text := product.Title + "\n" + product.Description
		flagged, reason, err := u.aiUsecase.ModerateText(context.Background(), text)
		if err != nil {
			log.Printf("[moderation] failed for product %d: %v", product.ID, err)
			return
		}
		if flagged {
			log.Printf("[moderation] product %d flagged: %s", product.ID, reason)
			if err := u.productDAO.SetFlagged(product.ID, true); err != nil {
				log.Printf("[moderation] failed to flag product %d: %v", product.ID, err)
			}
		}
	}()
}

func (u *productUsecase) GetProduct(id uint) (*model.Product, error) {
	product, err := u.productDAO.FindByID(id)
	if err != nil {
		return nil, err
	}
	if product == nil {
		return nil, ErrProductNotFound
	}
	return product, nil
}

func (u *productUsecase) ListProducts(filter dao.ProductFilter) ([]model.Product, int64, error) {
	return u.productDAO.List(filter)
}

func (u *productUsecase) UpdateProduct(ctx context.Context, id, sellerID uint, input UpdateProductInput) (*model.Product, error) {
	product, err := u.productDAO.FindByID(id)
	if err != nil {
		return nil, err
	}
	if product == nil {
		return nil, ErrProductNotFound
	}
	if product.SellerID != sellerID {
		return nil, ErrForbidden
	}

	if input.Title != "" {
		product.Title = util.SanitizeText(strings.TrimSpace(input.Title))
	}
	if input.Description != "" {
		product.Description = util.SanitizeText(strings.TrimSpace(input.Description))
	}
	if input.Price > 0 {
		product.Price = input.Price
	}
	if input.Category != "" {
		product.Category = input.Category
	}
	if input.Condition != "" {
		product.Condition = input.Condition
	}
	if input.ImageURL != "" {
		product.ImageURL = input.ImageURL
	}

	if err := u.productDAO.Update(product); err != nil {
		return nil, err
	}

	u.moderateInBackground(product)

	return product, nil
}

func (u *productUsecase) DeleteProduct(id, sellerID uint) error {
	product, err := u.productDAO.FindByID(id)
	if err != nil {
		return err
	}
	if product == nil {
		return ErrProductNotFound
	}
	if product.SellerID != sellerID {
		return ErrForbidden
	}
	return u.productDAO.Delete(id)
}

func (u *productUsecase) LikeProduct(userID, productID uint) error {
	existing, err := u.likeDAO.FindByUserAndProduct(userID, productID)
	if err != nil {
		return err
	}
	if existing != nil {
		return nil // 既にいいね済みは冪等に成功扱い
	}
	if err := u.likeDAO.Create(&model.Like{UserID: userID, ProductID: productID}); err != nil {
		return err
	}
	return u.productDAO.IncrementLikeCount(productID, 1)
}

func (u *productUsecase) UnlikeProduct(userID, productID uint) error {
	existing, err := u.likeDAO.FindByUserAndProduct(userID, productID)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}
	if err := u.likeDAO.Delete(userID, productID); err != nil {
		return err
	}
	return u.productDAO.IncrementLikeCount(productID, -1)
}

func (u *productUsecase) ListLikedProductIDs(userID uint) ([]uint, error) {
	return u.likeDAO.ListProductIDsByUser(userID)
}
