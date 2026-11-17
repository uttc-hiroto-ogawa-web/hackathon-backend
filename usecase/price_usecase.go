package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/pricing"
)

// PriceUsecase は「インターネット上の価格分布」を提供する。
//   - 出品前: 出品しようとする商品名と画像から分析(保存しない)
//   - 商品詳細: 出品済み商品の分析結果を一定期間保存して返す
type PriceUsecase interface {
	AnalyzeForListing(ctx context.Context, title string, image *ImageUpload) (*pricing.Result, error)
	GetForProduct(ctx context.Context, productID uint) (*pricing.Result, error)
}

type priceUsecase struct {
	service    *pricing.Service
	productDAO dao.ProductDAO
	priceDAO   dao.PriceDAO
	aiUsecase  AIUsecase
	ttl        time.Duration
	// 同じ商品の分析が同時に走らないようにする(外部API・AIの重複利用を防ぐ)
	locks sync.Map // productID(uint) -> *sync.Mutex
}

func NewPriceUsecase(service *pricing.Service, productDAO dao.ProductDAO, priceDAO dao.PriceDAO, aiUsecase AIUsecase, ttl time.Duration) PriceUsecase {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &priceUsecase{service: service, productDAO: productDAO, priceDAO: priceDAO, aiUsecase: aiUsecase, ttl: ttl}
}

// geminiGenerator は ai.GeminiClient を pricing.Generator として使うためのアダプタ。
type geminiGenerator struct{ client *ai.GeminiClient }

// NewPricingGenerator はGeminiを pricing.Generator に包む。clientがnilなら常に ErrAIUnavailable。
func NewPricingGenerator(client *ai.GeminiClient) pricing.Generator {
	return &geminiGenerator{client: client}
}

func (g *geminiGenerator) GenerateJSON(ctx context.Context, system, prompt string, images []pricing.Image) (string, error) {
	if g.client == nil {
		return "", ErrAIUnavailable
	}
	imgs := make([]ai.ImageInput, 0, len(images))
	for _, im := range images {
		imgs = append(imgs, ai.ImageInput{Data: im.Data, MimeType: im.MimeType})
	}
	return g.client.Generate(ctx, ai.Request{System: system, Prompt: prompt, Images: imgs, JSON: true})
}

func (u *priceUsecase) AnalyzeForListing(ctx context.Context, title string, image *ImageUpload) (*pricing.Result, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return nil, err
	}
	if image == nil {
		return nil, invalid("image", "商品の画像を選択してください。(画像と同じ商品の価格だけを集計します)")
	}
	mime, err := DetectImage(image.Data)
	if err != nil {
		return nil, err
	}
	// 禁止対象の商品名では、外部サイトの検索もしない
	if err := u.aiUsecase.CheckTitle(ctx, title); err != nil {
		return nil, err
	}
	return u.analyze(ctx, title, pricing.Image{Data: image.Data, MimeType: mime})
}

func (u *priceUsecase) GetForProduct(ctx context.Context, productID uint) (*pricing.Result, error) {
	product, err := u.productDAO.FindByID(productID)
	if err != nil {
		return nil, err
	}
	if product == nil {
		return nil, ErrProductNotFound
	}

	if res := u.cached(productID); res != nil {
		return res, nil
	}

	// 同じ商品の同時計算を直列化し、後続は先行の保存結果を使う
	lockAny, _ := u.locks.LoadOrStore(productID, &sync.Mutex{})
	lock := lockAny.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	if res := u.cached(productID); res != nil {
		return res, nil
	}

	image, err := u.productDAO.FindImage(productID)
	if err != nil {
		return nil, err
	}
	if image == nil {
		return nil, invalid("image", "この商品には画像がないため、価格分布を作成できません。")
	}
	res, err := u.analyze(ctx, product.Title, pricing.Image{Data: image.Data, MimeType: image.MimeType})
	if err != nil {
		return nil, err
	}
	if raw, merr := json.Marshal(res); merr == nil {
		if serr := u.priceDAO.Upsert(&model.PriceSnapshot{ProductID: productID, ResultJSON: string(raw), AnalyzedAt: res.AnalyzedAt}); serr != nil {
			log.Printf("price snapshot save failed: %v", serr)
		}
	}
	return res, nil
}

func (u *priceUsecase) cached(productID uint) *pricing.Result {
	snap, err := u.priceDAO.FindByProduct(productID)
	if err != nil || snap == nil || time.Since(snap.AnalyzedAt) > u.ttl {
		return nil
	}
	var res pricing.Result
	if err := json.Unmarshal([]byte(snap.ResultJSON), &res); err != nil {
		return nil
	}
	return &res
}

func (u *priceUsecase) analyze(ctx context.Context, query string, ref pricing.Image) (*pricing.Result, error) {
	// 外部API(1秒1リクエスト)で時間がかかるため、リクエスト側のキャンセルとは別に上限を設ける
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	res, err := u.service.Analyze(ctx, query, ref)
	switch {
	case err == nil:
		return res, nil
	case errors.Is(err, pricing.ErrNoSources):
		return nil, ErrPriceNotConfigured
	case errors.Is(err, pricing.ErrMatchUnavailable):
		return nil, ErrPriceUnavailable
	default:
		log.Printf("price analyze failed: %v", err)
		return nil, ErrPriceUnavailable
	}
}
