package usecase

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"hackathon-backend/ai"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/util"
)

const (
	MaxImageBytes      = 5 << 20 // 5MB
	maxTitleRunes      = 100
	maxDescriptionRune = 2000
	maxPrice           = 200_000 // 出品価格の上限(円)。フロント(utils/validation.ts)と一致させる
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
	// VideoDraftID は、AIで短縮した動画の下書きID(任意)。出品時に、その動画が商品に紐づく。
	VideoDraftID string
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
	ListMyProducts(sellerID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error)
	ListLikedProducts(userID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error)
	UpdateProduct(ctx context.Context, id, sellerID uint, input UpdateProductInput) (*model.Product, error)
	DeleteProduct(id, sellerID uint) error
	LikeProduct(userID, productID uint) error
	UnlikeProduct(userID, productID uint) error
	ListLikedProductIDs(userID uint) ([]uint, error)
}

type productUsecase struct {
	productDAO dao.ProductDAO
	likeDAO    dao.LikeDAO
	aiUsecase  AIUsecase    // 不適切コンテンツ自動検出に利用(nilの場合はモデレーションをスキップ)
	videoDAO   dao.VideoDAO // 商品動画の下書きの取得に利用(nilなら動画付きの出品は受け付けない)
}

// ProductOption は NewProductUsecase の任意設定。
type ProductOption func(*productUsecase)

// WithVideoDAO は、動画付きの出品を扱えるようにする。
func WithVideoDAO(videoDAO dao.VideoDAO) ProductOption {
	return func(u *productUsecase) { u.videoDAO = videoDAO }
}

func NewProductUsecase(productDAO dao.ProductDAO, likeDAO dao.LikeDAO, aiUsecase AIUsecase, opts ...ProductOption) ProductUsecase {
	u := &productUsecase{productDAO: productDAO, likeDAO: likeDAO, aiUsecase: aiUsecase}
	for _, opt := range opts {
		opt(u)
	}
	return u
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
		return invalid("price", "価格は1〜200,000円の範囲で入力してください。")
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

	// 禁止対象(薬物・危険物・人権侵害など)の出品は、保存する前にAIで審査して拒否する
	if err := u.screenListing(ctx, title, description, input.Image); err != nil {
		return nil, err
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

	// AIで短縮した動画があれば、商品に紐づける(元の動画はサーバーに残っておらず、保存されるのは短縮後の動画だけ)
	var productVideo *model.ProductVideo
	if input.VideoDraftID != "" {
		if u.videoDAO == nil || !draftIDPattern.MatchString(input.VideoDraftID) {
			return nil, invalid("video", "動画を扱えません。")
		}
		draft, err := u.videoDAO.FindDraft(input.VideoDraftID, sellerID, time.Now())
		if err != nil {
			return nil, err
		}
		if draft == nil || !draft.HasClip() {
			return nil, invalid("video", "短縮した動画が見つかりません。もう一度、動画を短縮してください。")
		}
		productVideo = &model.ProductVideo{
			MimeType: draft.MimeType, DurationMs: draft.DurationMs, SizeBytes: len(draft.Data), Data: draft.Data,
		}
	}

	err := u.productDAO.CreateListing(dao.NewListing{
		Product: product, Image: image, Video: productVideo,
		VideoDraftID: input.VideoDraftID, UserID: sellerID,
	})
	if err != nil {
		return nil, err
	}

	return product, nil
}

// screenListing は出品内容を審査する。禁止対象なら *ProhibitedError を返す。
func (u *productUsecase) screenListing(ctx context.Context, title, description string, image *ImageUpload) error {
	if u.aiUsecase == nil {
		return nil
	}
	var img *ai.ImageInput
	if image != nil {
		img = &ai.ImageInput{Data: image.Data, MimeType: http.DetectContentType(image.Data)}
	}
	return u.aiUsecase.ModerateListing(ctx, title, description, img)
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

func (u *productUsecase) ListMyProducts(sellerID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error) {
	return u.productDAO.List(dao.ProductFilter{
		ProductSearch:  search,
		SellerID:       sellerID,
		IncludeFlagged: true,
		Page:           page,
		Limit:          limit,
	})
}

func (u *productUsecase) ListLikedProducts(userID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error) {
	return u.productDAO.ListLikedBy(userID, search, page, limit)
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

	// 商品名・説明を変更する場合も、出品時と同じ審査を通す(承認後に禁止対象へ書き換える抜け道を塞ぐ)
	if strings.TrimSpace(input.Title) != "" || strings.TrimSpace(input.Description) != "" {
		if err := u.screenListing(ctx, product.Title, product.Description, nil); err != nil {
			return nil, err
		}
	}

	if err := u.productDAO.Update(product); err != nil {
		return nil, err
	}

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
