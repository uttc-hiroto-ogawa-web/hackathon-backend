package test

import (
	"context"
	"testing"

	"flea-market-app/backend/dao"
	"flea-market-app/backend/model"
	"flea-market-app/backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- フェイクDAO実装(DBを使わずusecase層のロジックだけを検証するため) ----

type fakeProductDAO struct {
	products map[uint]*model.Product
	nextID   uint
}

func newFakeProductDAO() *fakeProductDAO {
	return &fakeProductDAO{products: map[uint]*model.Product{}, nextID: 1}
}

func (f *fakeProductDAO) Create(p *model.Product) error {
	p.ID = f.nextID
	f.nextID++
	f.products[p.ID] = p
	return nil
}
func (f *fakeProductDAO) FindByID(id uint) (*model.Product, error) {
	p, ok := f.products[id]
	if !ok {
		return nil, nil
	}
	return p, nil
}
func (f *fakeProductDAO) List(filter dao.ProductFilter) ([]model.Product, int64, error) {
	var out []model.Product
	for _, p := range f.products {
		out = append(out, *p)
	}
	return out, int64(len(out)), nil
}
func (f *fakeProductDAO) Update(p *model.Product) error {
	f.products[p.ID] = p
	return nil
}
func (f *fakeProductDAO) Delete(id uint) error {
	delete(f.products, id)
	return nil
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
	likes map[string]*model.Like
}

func newFakeLikeDAO() *fakeLikeDAO {
	return &fakeLikeDAO{likes: map[string]*model.Like{}}
}
func key(userID, productID uint) string {
	return string(rune(userID)) + "_" + string(rune(productID))
}
func (f *fakeLikeDAO) Create(l *model.Like) error {
	f.likes[key(l.UserID, l.ProductID)] = l
	return nil
}
func (f *fakeLikeDAO) Delete(userID, productID uint) error {
	delete(f.likes, key(userID, productID))
	return nil
}
func (f *fakeLikeDAO) FindByUserAndProduct(userID, productID uint) (*model.Like, error) {
	l, ok := f.likes[key(userID, productID)]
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

// ---- テスト本体 ----

func TestCreateProduct_Success(t *testing.T) {
	productDAO := newFakeProductDAO()
	likeDAO := newFakeLikeDAO()
	uc := usecase.NewProductUsecase(productDAO, likeDAO, &fakeAIUsecase{})

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "テスト商品", Price: 1000, Category: "本",
	})

	require.NoError(t, err)
	assert.Equal(t, "テスト商品", product.Title)
	assert.Equal(t, model.StatusOnSale, product.Status)
	assert.Equal(t, uint(1), product.SellerID)
}

func TestCreateProduct_EmptyTitle_ReturnsError(t *testing.T) {
	uc := usecase.NewProductUsecase(newFakeProductDAO(), newFakeLikeDAO(), &fakeAIUsecase{})

	_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "   ", Price: 100,
	})

	assert.Error(t, err)
}

func TestCreateProduct_NegativePrice_ReturnsError(t *testing.T) {
	uc := usecase.NewProductUsecase(newFakeProductDAO(), newFakeLikeDAO(), &fakeAIUsecase{})

	_, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{
		Title: "商品", Price: -100,
	})

	assert.Error(t, err)
}

func TestUpdateProduct_ForbiddenForNonOwner(t *testing.T) {
	productDAO := newFakeProductDAO()
	uc := usecase.NewProductUsecase(productDAO, newFakeLikeDAO(), &fakeAIUsecase{})

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{Title: "商品A", Price: 500})
	require.NoError(t, err)

	_, err = uc.UpdateProduct(context.Background(), product.ID, 999, usecase.UpdateProductInput{Title: "改ざん"})
	assert.ErrorIs(t, err, usecase.ErrForbidden)
}

func TestLikeAndUnlikeProduct(t *testing.T) {
	productDAO := newFakeProductDAO()
	likeDAO := newFakeLikeDAO()
	uc := usecase.NewProductUsecase(productDAO, likeDAO, &fakeAIUsecase{})

	product, err := uc.CreateProduct(context.Background(), 1, usecase.CreateProductInput{Title: "商品", Price: 100})
	require.NoError(t, err)

	require.NoError(t, uc.LikeProduct(2, product.ID))
	liked, err := productDAO.FindByID(product.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, liked.LikeCount)

	require.NoError(t, uc.UnlikeProduct(2, product.ID))
	unliked, err := productDAO.FindByID(product.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, unliked.LikeCount)
}
