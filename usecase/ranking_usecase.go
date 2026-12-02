package usecase

import (
	"sync"
	"time"

	"hackathon-backend/dao"
	"hackathon-backend/model"
)

// RankingSize はランキングに載せる件数。
const RankingSize = 30

// rankingCacheTTL は、公開APIの負荷を抑えるための、ランキングの結果の保持時間。
const rankingCacheTTL = 60 * time.Second

// RankingItem はランキングの1行。
type RankingItem struct {
	Rank    int           `json:"rank"`
	Count   int64         `json:"count"` // アクセス数 または いいね数
	Product model.Product `json:"product"`
}

// RankingResult はランキング全体。
type RankingResult struct {
	Type  string        `json:"type"` // "views" または "likes"
	Items []RankingItem `json:"items"`
}

type RankingUsecase interface {
	// Get は種類("views"/"likes")のランキングを返す。未ログインでも呼べる。
	Get(kind string) (*RankingResult, error)
	// RecordView は、ログイン済みユーザーが商品ページを見たことを記録する。
	// 出品者本人・販売中でない商品・不適切と判定された商品は数えない(エラーにはしない)。
	RecordView(userID, productID uint) error
}

type rankingUsecase struct {
	rankingDAO dao.RankingDAO
	productDAO dao.ProductDAO
	mu         sync.Mutex
	cache      map[dao.RankingKind]cachedRanking
	now        func() time.Time
	// adminRole は、ユーザーの管理者権限(無ければ空)を調べる。管理者の閲覧は、アクセス数に数えない。
	adminRole func(userID uint) (string, error)
}

type cachedRanking struct {
	at     time.Time
	result *RankingResult
}

func NewRankingUsecase(rankingDAO dao.RankingDAO, productDAO dao.ProductDAO) RankingUsecase {
	return &rankingUsecase{
		rankingDAO: rankingDAO,
		productDAO: productDAO,
		cache:      map[dao.RankingKind]cachedRanking{},
		now:        time.Now,
	}
}

// WithAdminRole は、管理者(管理運用者・管理閲覧者)の商品詳細の閲覧を、アクセス数のランキングに数えないための設定。
// 管理者になる前の閲覧は、そのまま数える(過去の記録は変えない)。
func WithAdminRole(r RankingUsecase, lookup func(userID uint) (string, error)) RankingUsecase {
	if impl, ok := r.(*rankingUsecase); ok {
		impl.adminRole = lookup
	}
	return r
}

func parseRankingKind(kind string) (dao.RankingKind, error) {
	switch dao.RankingKind(kind) {
	case dao.RankingViews:
		return dao.RankingViews, nil
	case dao.RankingLikes:
		return dao.RankingLikes, nil
	}
	return "", invalid("type", "ランキングの種類が不正です。")
}

func (u *rankingUsecase) Get(kind string) (*RankingResult, error) {
	k, err := parseRankingKind(kind)
	if err != nil {
		return nil, err
	}
	u.mu.Lock()
	if c, ok := u.cache[k]; ok && u.now().Sub(c.at) < rankingCacheTTL {
		u.mu.Unlock()
		return c.result, nil
	}
	u.mu.Unlock()

	ranked, err := u.rankingDAO.Top(k, RankingSize)
	if err != nil {
		return nil, err
	}
	result := &RankingResult{Type: string(k), Items: make([]RankingItem, 0, len(ranked))}
	for i, r := range ranked {
		result.Items = append(result.Items, RankingItem{Rank: i + 1, Count: r.Count, Product: r.Product})
	}
	u.mu.Lock()
	u.cache[k] = cachedRanking{at: u.now(), result: result}
	u.mu.Unlock()
	return result, nil
}

func (u *rankingUsecase) RecordView(userID, productID uint) error {
	product, err := u.productDAO.FindByID(productID)
	if err != nil {
		return err
	}
	if product == nil {
		return ErrProductNotFound
	}
	if product.SellerID == userID || product.Status != model.StatusOnSale || product.IsFlagged {
		return nil
	}
	// 管理者の閲覧は数えない(権限は、リクエストのたびにDBで確認する)
	if u.adminRole != nil {
		role, err := u.adminRole(userID)
		if err != nil {
			return err
		}
		if role != "" {
			return nil
		}
	}
	return u.rankingDAO.RecordView(productID, userID, today(u.now()))
}
