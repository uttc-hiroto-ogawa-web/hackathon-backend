package usecase

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"log"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/util"
)

const (
	MaxImageBytes      = 5 << 20 // 5MB
	maxTitleRunes      = 100
	maxDescriptionRune = 2000
	maxPrice           = 10_000_000
)

// 許可するカテゴリ・商品状態。フロントエンドの選択肢(src/types/product.ts)と一致させる。
var (
	allowedCategories = map[string]bool{"fashion": true, "electronics": true, "book": true, "hobby": true, "other": true}
	allowedConditions = map[string]bool{"new": true, "like_new": true, "good": true, "fair": true, "poor": true}
	allowedImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}
)

// ImageUpload はアップロードされた商品画像。
type ImageUpload struct {
	Data     []byte
	MimeType string
}

// DetectImage は画像のサイズと実際の中身(先頭バイト)を検査し、MIMEタイプを返す。
// クライアントが申告するContent-Typeは信用しない。
func DetectImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", invalid("image", "画像ファイルが空です。")
	}
	if len(data) > MaxImageBytes {
		return "", invalid("image", "画像は5MB以下にしてください。")
	}
	mime := http.DetectContentType(data)
	if !allowedImageTypes[mime] {
		return "", invalid("image", "画像はJPEG/PNG/GIF/WebPのみ使用できます。")
	}
	return mime, nil
}

// CreateProductInput は商品出品時の入力データ。
type CreateProductInput struct {
	Title       string
	Description string
	Price       int
	Category    string
	Condition   string
	Image       *ImageUpload // 任意
}

// UpdateProductInput は商品編集時の入力データ(空文字/0は「変更なし」として扱う)。
type UpdateProductInput struct {
	Title       string
	Description string
	Price       int
	Category    string
	Condition   string
}

type ProductUsecase interface {
	CreateProduct(ctx context.Context, sellerID uint, input CreateProductInput) (*model.Product, error)
	GetProduct(id uint) (*model.Product, error)
	GetProductImage(id uint) (*model.ProductImage, error)
	ListProducts(filter dao.ProductFilter) ([]model.Product, int64, error)
	ListMyProducts(sellerID uint, page, limit int) ([]model.Product, int64, error)
	ListLikedProducts(userID uint, page, limit int) ([]model.Product, int64, error)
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

func validateTitle(title string) error {
	n := utf8.RuneCountInString(title)
	if n < 1 {
		return invalid("title", "商品名を入力してください。")
	}
	if n > maxTitleRunes {
		return invalid("title", "商品名は100文字以内で入力してください。")
	}
	return nil
}

func validateDescription(desc string) error {
	if utf8.RuneCountInString(desc) < 1 {
		return invalid("description", "商品説明を入力してください。")
	}
	if utf8.RuneCountInString(desc) > maxDescriptionRune {
		return invalid("description", "商品説明は2000文字以内で入力してください。")
	}
	return nil
}

func validatePrice(price int) error {
	if price < 1 || price > maxPrice {
		return invalid("price", "価格は1〜10,000,000円の範囲で入力してください。")
	}
	return nil
}

func (u *productUsecase) CreateProduct(ctx context.Context, sellerID uint, input CreateProductInput) (*model.Product, error) {
	title := strings.TrimSpace(input.Title)
	description := strings.TrimSpace(input.Description)
	category := strings.TrimSpace(input.Category)
	condition := strings.TrimSpace(input.Condition)

	if err := validateTitle(title); err != nil {
		return nil, err
	}
	if err := validateDescription(description); err != nil {
		return nil, err
	}
	if err := validatePrice(input.Price); err != nil {
		return nil, err
	}
	if category == "" {
		category = "other"
	}
	if !allowedCategories[category] {
		return nil, invalid("category", "カテゴリが不正です。")
	}
	if condition == "" {
		condition = "good"
	}
	if !allowedConditions[condition] {
		return nil, invalid("condition", "商品の状態が不正です。")
	}

	var image *model.ProductImage
	if input.Image != nil {
		mime, err := DetectImage(input.Image.Data)
		if err != nil {
			return nil, err
		}
		image = &model.ProductImage{MimeType: mime, Data: input.Image.Data}
	}

	product := &model.Product{
		SellerID:    sellerID,
		Title:       util.SanitizeText(title),
		Description: util.SanitizeText(description),
		Price:       input.Price,
		Category:    category,
		Condition:   condition,
		Status:      model.StatusOnSale,
	}

	var err error
	if image != nil {
		err = u.productDAO.CreateWithImage(product, image)
	} else {
		err = u.productDAO.Create(product)
	}
	if err != nil {
		return nil, err
	}

	// 不適切コンテンツの自動検出はベストエフォート。AI APIが失敗しても出品自体は成立させる。
	u.moderateInBackground(product.ID, title, description, input.Image)

	return product, nil
}

// moderateInBackground はタイトル・説明文・画像をGeminiでチェックし、不適切と判定されれば
// 商品に is_flagged を立てて一覧から除外する。AI APIの一時的な障害で出品機能全体を止めないよう、
// エラーはログに残すのみとする。
func (u *productUsecase) moderateInBackground(productID uint, title, description string, image *ImageUpload) {
	if u.aiUsecase == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()

		flagged, reason, err := u.aiUsecase.ModerateText(ctx, title+"\n"+description)
		if err != nil {
			log.Printf("[moderation] text check failed for product %d: %v", productID, err)
		}
		if !flagged && image != nil {
			imgFlagged, imgReason, imgErr := u.aiUsecase.ModerateImage(ctx, image.Data, http.DetectContentType(image.Data))
			if imgErr != nil {
				log.Printf("[moderation] image check failed for product %d: %v", productID, imgErr)
			}
			flagged, reason = imgFlagged, imgReason
		}
		if flagged {
			log.Printf("[moderation] product %d flagged: %s", productID, reason)
			if err := u.productDAO.SetFlagged(productID, true); err != nil {
				log.Printf("[moderation] failed to flag product %d: %v", productID, err)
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

func (u *productUsecase) GetProductImage(id uint) (*model.ProductImage, error) {
	image, err := u.productDAO.FindImage(id)
	if err != nil {
		return nil, err
	}
	if image == nil {
		return nil, ErrProductNotFound
	}
	return image, nil
}

func (u *productUsecase) ListProducts(filter dao.ProductFilter) ([]model.Product, int64, error) {
	return u.productDAO.List(filter)
}

func (u *productUsecase) ListMyProducts(sellerID uint, page, limit int) ([]model.Product, int64, error) {
	return u.productDAO.List(dao.ProductFilter{
		SellerID:       sellerID,
		IncludeFlagged: true,
		Page:           page,
		Limit:          limit,
	})
}

func (u *productUsecase) ListLikedProducts(userID uint, page, limit int) ([]model.Product, int64, error) {
	return u.productDAO.ListLikedBy(userID, page, limit)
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
	// 購入済みの商品は、購入者との取引内容が変わってしまうため編集できない
	if product.Status == model.StatusSold {
		return nil, ErrProductSold
	}

	if t := strings.TrimSpace(input.Title); t != "" {
		if err := validateTitle(t); err != nil {
			return nil, err
		}
		product.Title = util.SanitizeText(t)
	}
	if d := strings.TrimSpace(input.Description); d != "" {
		if err := validateDescription(d); err != nil {
			return nil, err
		}
		product.Description = util.SanitizeText(d)
	}
	if input.Price != 0 {
		if err := validatePrice(input.Price); err != nil {
			return nil, err
		}
		product.Price = input.Price
	}
	if input.Category != "" {
		if !allowedCategories[input.Category] {
			return nil, invalid("category", "カテゴリが不正です。")
		}
		product.Category = input.Category
	}
	if input.Condition != "" {
		if !allowedConditions[input.Condition] {
			return nil, invalid("condition", "商品の状態が不正です。")
		}
		product.Condition = input.Condition
	}

	if err := u.productDAO.Update(product); err != nil {
		return nil, err
	}

	u.moderateInBackground(product.ID, product.Title, product.Description, nil)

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
	// 購入済みの商品を消すと、DBの外部キー(ON DELETE CASCADE)で購入者の購入履歴まで消えてしまうため禁止する
	if product.Status == model.StatusSold {
		return ErrProductSold
	}
	// 確認後に購入された場合に備え、削除は「売却済みでないこと」を条件にした1文で行う。
	deleted, err := u.productDAO.DeleteUnsold(id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrProductSold
	}
	return nil
}

func (u *productUsecase) LikeProduct(userID, productID uint) error {
	product, err := u.productDAO.FindByID(productID)
	if err != nil {
		return err
	}
	if product == nil {
		return ErrProductNotFound
	}
	existing, err := u.likeDAO.FindByUserAndProduct(userID, productID)
	if err != nil {
		return err
	}
	if existing != nil {
		return nil // 既にいいね済みは冪等に成功扱い
	}
	if err := u.likeDAO.Create(&model.Like{UserID: userID, ProductID: productID}); err != nil {
		if isDuplicateKeyError(err) {
			return nil // 同時リクエストで先に登録された場合も成功扱い
		}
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
