package test

import (
	"context"
	"testing"

	"hackathon-backend/ai"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- フェイクDAO実装(DBを使わずusecase層のロジックだけを検証するため) ----

type fakeProductDAO struct {
	products map[uint]*model.Product
	images   map[uint]*model.ProductImage
	nextID   uint
}

func newFakeProductDAO() *fakeProductDAO {
	return &fakeProductDAO{
		products: map[uint]*model.Product{},
		images:   map[uint]*model.ProductImage{},
		nextID:   1,
	}
}

func (f *fakeProductDAO) Create(p *model.Product) error {
	p.ID = f.nextID
	f.nextID++
	f.products[p.ID] = p
	return nil
}
func (f *fakeProductDAO) CreateListing(l dao.NewListing) error {
	if err := f.Create(l.Product); err != nil {
		return err
	}
	if l.Image != nil {
		l.Image.ProductID = l.Product.ID
		f.images[l.Product.ID] = l.Image
		l.Product.ImageURL = "/api/products/image"
	}
	l.Product.HasVideo = l.Video != nil
	return nil
}
func (f *fakeProductDAO) FindByID(id uint) (*model.Product, error) {
	p, ok := f.products[id]
	if !ok {
		return nil, nil
	}
	return p, nil
}
func (f *fakeProductDAO) FindImage(productID uint) (*model.ProductImage, error) {
	img, ok := f.images[productID]
	if !ok {
		return nil, nil
	}
	return img, nil
}
func (f *fakeProductDAO) List(filter dao.ProductFilter) ([]model.Product, int64, error) {
	var out []model.Product
	for _, p := range f.products {
		out = append(out, *p)
	}
	return out, int64(len(out)), nil
}
func (f *fakeProductDAO) ListLikedBy(userID uint, search model.ProductSearch, page, limit int) ([]model.Product, int64, error) {
	return nil, 0, nil
}
func (f *fakeProductDAO) Update(p *model.Product) error {
	f.products[p.ID] = p
	return nil
}
func (f *fakeProductDAO) Delete(id uint) error {
	delete(f.products, id)
	return nil
}
func (f *fakeProductDAO) CountOnSaleBySeller(sellerID uint) (int64, error) {
	var n int64
	for _, p := range f.products {
		if p.SellerID == sellerID && p.Status == model.StatusOnSale {
			n++
		}
	}
	return n, nil
}
func (f *fakeProductDAO) DeleteUnsold(id uint) (bool, error) {
	p, ok := f.products[id]
	if !ok || p.Status == model.StatusSold {
		return false, nil
	}
	delete(f.products, id)
	return true, nil
}
func (f *fakeProductDAO) UpdateStatus(id uint, status model.ProductStatus) error {
	if p, ok := f.products[id]; ok {
		p.Status = status
	}
	return nil
}
func (f *fakeProductDAO) SetFlagged(id uint, flagged bool) error {
	if p, ok := f.products[id]; ok {
		p.IsFlagged = flagged
	}
	return nil
}
func (f *fakeProductDAO) IncrementLikeCount(id uint, delta int) error {
	if p, ok := f.products[id]; ok {
		p.LikeCount += delta
	}
	return nil
}

type fakeLikeDAO struct {
	likes map[[2]uint]*model.Like
}

func newFakeLikeDAO() *fakeLikeDAO {
	return &fakeLikeDAO{likes: map[[2]uint]*model.Like{}}
}
func (f *fakeLikeDAO) Create(l *model.Like) error {
	f.likes[[2]uint{l.UserID, l.ProductID}] = l
	return nil
}
func (f *fakeLikeDAO) Delete(userID, productID uint) error {
	delete(f.likes, [2]uint{userID, productID})
	return nil
}
func (f *fakeLikeDAO) FindByUserAndProduct(userID, productID uint) (*model.Like, error) {
	l, ok := f.likes[[2]uint{userID, productID}]
	if !ok {
		return nil, nil
	}
	return l, nil
}
func (f *fakeLikeDAO) ListProductIDsByUser(userID uint) ([]uint, error) {
	var ids []uint
	for _, l := range f.likes {
		if l.UserID == userID {
			ids = append(ids, l.ProductID)
		}
	}
	return ids, nil
}

// fakeAIUsecase はGemini APIを叩かずにモデレーション結果を固定で返す。
type fakeAIUsecase struct{}

func (f *fakeAIUsecase) GenerateProductDescription(ctx context.Context, title, category, condition, keywords string) (string, error) {
	return "generated description", nil
}
func (f *fakeAIUsecase) AnswerQuestion(ctx context.Context, title, description, question string) (string, error) {
	return "generated answer", nil
}
func (f *fakeAIUsecase) AnalyzeImageCaptionRelation(ctx context.Context, imageBytes []byte, mimeType, caption string) (string, error) {
	return "analysis", nil
}
func (f *fakeAIUsecase) ModerateText(ctx context.Context, text string) (bool, string, error) {
	return false, "", nil
}
func (f *fakeAIUsecase) ModerateImage(ctx context.Context, imageBytes []byte, mimeType string) (bool, string, error) {
	return false, "", nil
}

func (f *fakeAIUsecase) ModerateListing(ctx context.Context, title, description string, image *ai.ImageInput) error {
	return nil
}
func (f *fakeAIUsecase) SelectVideoSegment(ctx context.Context, req usecase.VideoSegmentRequest) (float64, error) {
	return 0, nil
}
func (f *fakeAIUsecase) CheckTitle(ctx context.Context, title string) error { return nil }

func newUsecase() (usecase.ProductUsecase, *fakeProductDAO) {
	productDAO := newFakeProductDAO()
	return usecase.NewProductUsecase(productDAO, newFakeLikeDAO(), &fakeAIUsecase{}), productDAO
}

// 最小のPNGヘッダ(http.DetectContentType が image/png と判定できる先頭バイト列)。
var pngBytes = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0}

// ---- テスト本体 ----

func TestCreateProduct_Success(t *testing.T) {
	uc, _ := newUsecase()

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "テスト商品", Description: "説明", Price: 1000, Category: "book",
	})

	require.NoError(t, err)
	assert.Equal(t, "テスト商品", product.Title)
	assert.Equal(t, model.StatusOnSale, product.Status)
	assert.Equal(t, uint(1), product.SellerID)
	assert.Equal(t, "good", product.Condition, "状態は未指定ならgoodになる")
}

func TestCreateProduct_EscapesHTML(t *testing.T) {
	uc, _ := newUsecase()

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "<script>alert(1)</script>", Description: "説明", Price: 100,
	})

	require.NoError(t, err)
	assert.NotContains(t, product.Title, "<script>")
}

func TestCreateProduct_EmptyTitle_ReturnsValidationError(t *testing.T) {
	uc, _ := newUsecase()

	_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "   ", Description: "説明", Price: 100,
	})

	var ve *usecase.ValidationError
	require.ErrorAs(t, err, &ve)
	assert.Equal(t, "title", ve.Field)
}

func TestCreateProduct_InvalidPrice_ReturnsError(t *testing.T) {
	uc, _ := newUsecase()

	for _, price := range []int{-100, 0, 200_001, 10_000_000} {
		_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
			Title: "商品", Description: "説明", Price: price,
		})
		assert.Error(t, err, "price=%d", price)
	}
}

// 価格の上限(20万円)ちょうどは出品できる
func TestCreateProduct_MaxPrice_Succeeds(t *testing.T) {
	uc, _ := newUsecase()

	_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "商品", Description: "説明", Price: 200_000, Category: "book",
	})
	assert.NoError(t, err)
}

func TestCreateProduct_InvalidCategory_ReturnsError(t *testing.T) {
	uc, _ := newUsecase()

	_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "商品", Description: "説明", Price: 100, Category: "'; DROP TABLE products;--",
	})
	assert.Error(t, err)
}

func TestCreateProduct_WithImage_StoresImage(t *testing.T) {
	uc, productDAO := newUsecase()

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "画像あり", Description: "説明", Price: 100,
		Image: &usecase.ImageUpload{Data: pngBytes},
	})

	require.NoError(t, err)
	assert.NotEmpty(t, product.ImageURL)
	assert.Equal(t, "image/png", productDAO.images[product.ID].MimeType)
}

func TestCreateProduct_NonImageFile_Rejected(t *testing.T) {
	uc, _ := newUsecase()

	_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "偽装", Description: "説明", Price: 100,
		Image: &usecase.ImageUpload{Data: []byte("<html><script>alert(1)</script></html>")},
	})
	assert.Error(t, err)
}

func TestUpdateProduct_ForbiddenForNonOwner(t *testing.T) {
	uc, _ := newUsecase()

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{Title: "商品A", Description: "説明", Price: 500})
	require.NoError(t, err)

	_, err = uc.UpdateProduct(context.Background(), product.ID, 999, usecase.UpdateProductInput{Title: "改ざん"})
	assert.ErrorIs(t, err, usecase.ErrForbidden)
}

func TestLikeAndUnlikeProduct(t *testing.T) {
	uc, productDAO := newUsecase()

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{Title: "商品", Description: "説明", Price: 100})
	require.NoError(t, err)

	require.NoError(t, uc.LikeProduct(2, product.ID))
	liked, err := productDAO.FindByID(product.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, liked.LikeCount)

	// 二重にいいねしてもカウントは増えない(冪等)
	require.NoError(t, uc.LikeProduct(2, product.ID))
	liked, _ = productDAO.FindByID(product.ID)
	assert.Equal(t, 1, liked.LikeCount)

	require.NoError(t, uc.UnlikeProduct(2, product.ID))
	unliked, err := productDAO.FindByID(product.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, unliked.LikeCount)
}

func TestLikeProduct_NotFound(t *testing.T) {
	uc, _ := newUsecase()
	assert.ErrorIs(t, uc.LikeProduct(1, 9999), usecase.ErrProductNotFound)
}

func TestDeleteProduct_CancelListing(t *testing.T) {
	uc, dao := newUsecase()
	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{Title: "商品A", Description: "説明", Price: 500})
	require.NoError(t, err)

	// 他人は取り消せない
	assert.ErrorIs(t, uc.DeleteProduct(product.ID, 2), usecase.ErrForbidden)
	// 出品者本人は取り消せる
	require.NoError(t, uc.DeleteProduct(product.ID, 1))
	_, exists := dao.products[product.ID]
	assert.False(t, exists)
	assert.ErrorIs(t, uc.DeleteProduct(product.ID, 1), usecase.ErrProductNotFound)
}

func TestDeleteProduct_SoldIsRefused(t *testing.T) {
	uc, dao := newUsecase()
	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{Title: "商品B", Description: "説明", Price: 500})
	require.NoError(t, err)
	dao.products[product.ID].Status = model.StatusSold

	assert.ErrorIs(t, uc.DeleteProduct(product.ID, 1), usecase.ErrProductSold)
	_, exists := dao.products[product.ID]
	assert.True(t, exists, "売却済みの商品(購入履歴の元)は消えない")
}
