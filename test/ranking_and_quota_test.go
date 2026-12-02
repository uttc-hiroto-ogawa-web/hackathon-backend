package test

import (
	"context"
	"errors"
	"testing"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/audit"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- ランキング ----

type fakeRankingDAO struct {
	views   []string // "productID:userID:date"
	topCall int
	top     []dao.RankedProduct
}

func (f *fakeRankingDAO) RecordView(productID, userID uint, date string) error {
	f.views = append(f.views, date)
	return nil
}
func (f *fakeRankingDAO) Top(kind dao.RankingKind, limit int) ([]dao.RankedProduct, error) {
	f.topCall++
	return f.top, nil
}

func TestRanking_GetRejectsUnknownType(t *testing.T) {
	u := usecase.NewRankingUsecase(&fakeRankingDAO{}, newFakeProductDAO())
	_, err := u.Get("sales; DROP TABLE products")
	var ve *usecase.ValidationError
	require.True(t, errors.As(err, &ve))
}

func TestRanking_GetNumbersRanksAndCaches(t *testing.T) {
	r := &fakeRankingDAO{top: []dao.RankedProduct{
		{Product: model.Product{ID: 7, Title: "a"}, Count: 5},
		{Product: model.Product{ID: 3, Title: "b"}, Count: 2},
	}}
	u := usecase.NewRankingUsecase(r, newFakeProductDAO())
	res, err := u.Get("views")
	require.NoError(t, err)
	require.Len(t, res.Items, 2)
	assert.Equal(t, 1, res.Items[0].Rank)
	assert.Equal(t, int64(5), res.Items[0].Count)
	assert.Equal(t, 2, res.Items[1].Rank)
	// 続けて呼んでもDBを引き直さない(公開APIの負荷対策)
	_, err = u.Get("views")
	require.NoError(t, err)
	assert.Equal(t, 1, r.topCall)
}

func TestRanking_RecordViewIgnoresSellerSoldAndFlagged(t *testing.T) {
	pdao := newFakeProductDAO()
	pdao.products[1] = &model.Product{ID: 1, SellerID: 10, Status: model.StatusOnSale}
	pdao.products[2] = &model.Product{ID: 2, SellerID: 10, Status: model.StatusSold}
	pdao.products[3] = &model.Product{ID: 3, SellerID: 10, Status: model.StatusOnSale, IsFlagged: true}
	r := &fakeRankingDAO{}
	u := usecase.NewRankingUsecase(r, pdao)

	require.NoError(t, u.RecordView(10, 1)) // 出品者本人
	require.NoError(t, u.RecordView(20, 2)) // 売り切れ
	require.NoError(t, u.RecordView(20, 3)) // 不適切
	assert.Empty(t, r.views)

	require.NoError(t, u.RecordView(20, 1)) // 出品者以外のログイン済みユーザー
	assert.Len(t, r.views, 1)

	assert.ErrorIs(t, u.RecordView(20, 999), usecase.ErrProductNotFound)
}

// 管理者(管理運用者・管理閲覧者)の閲覧は数えない。管理者になる前の閲覧の記録は、そのまま残る(消さない)。
func TestRanking_RecordViewIgnoresAdmins(t *testing.T) {
	pdao := newFakeProductDAO()
	pdao.products[1] = &model.Product{ID: 1, SellerID: 10, Status: model.StatusOnSale}
	r := &fakeRankingDAO{}
	roles := map[uint]string{30: model.RoleOperator, 31: model.RoleViewer}
	u := usecase.WithAdminRole(usecase.NewRankingUsecase(r, pdao), func(id uint) (string, error) { return roles[id], nil })

	require.NoError(t, u.RecordView(30, 1)) // 管理運用者
	require.NoError(t, u.RecordView(31, 1)) // 管理閲覧者
	assert.Empty(t, r.views)

	require.NoError(t, u.RecordView(20, 1)) // 一般ユーザーは数える
	assert.Len(t, r.views, 1)

	// 権限を外されたあとの閲覧は、また数える
	delete(roles, 30)
	require.NoError(t, u.RecordView(30, 1))
	assert.Len(t, r.views, 2)
}

// ---- AIの1日の利用上限 ----

type fakeUsageDAO struct{ used map[string]int64 }

func (f *fakeUsageDAO) Used(userID uint, date string) (int64, error) {
	return f.used[date], nil
}
func (f *fakeUsageDAO) Add(userID uint, date string, tokens int64) error {
	f.used[date] += tokens
	return nil
}
func (f *fakeUsageDAO) DeleteOlderThan(date string) error { return nil }

func TestAIQuota_DefaultLimitIsThreeListings(t *testing.T) {
	assert.Equal(t, usecase.MaxAITokensPerListing()*3, usecase.DefaultAIDailyTokenLimit())
	assert.Greater(t, usecase.MaxAITokensPerListing(), int64(0))
}

func TestAIQuota_StopsAtLimitAndCountsTokens(t *testing.T) {
	d := &fakeUsageDAO{used: map[string]int64{}}
	m := usecase.NewAIUsageMeter(d, 1000)
	ctx := context.Background()

	require.NoError(t, m.Check(ctx, 1))
	m.Record(ctx, 1, 600)
	require.NoError(t, m.Check(ctx, 1)) // 600 < 1000
	m.Record(ctx, 1, 500)
	assert.ErrorIs(t, m.Check(ctx, 1), ai.ErrQuotaExceeded) // 1100 >= 1000

	m.Record(ctx, 1, 0) // 0以下は数えない
	remaining, used, err := m.Remaining(1)
	require.NoError(t, err)
	assert.Equal(t, int64(0), remaining)
	assert.Equal(t, int64(1100), used)
}

// ---- 異常検知 ----

func TestDetector_ThresholdCooldownAndBlock(t *testing.T) {
	rule := audit.Rule{Name: "t", Window: time.Minute, Threshold: 3, Cooldown: time.Minute, BlockFor: time.Minute}
	d := audit.NewDetector()

	assert.False(t, d.Observe(rule, "user:1"))
	assert.False(t, d.Observe(rule, "user:1"))
	_, blocked := d.Blocked(rule, "user:1")
	assert.False(t, blocked)

	assert.True(t, d.Observe(rule, "user:1")) // 3回目で発火
	_, blocked = d.Blocked(rule, "user:1")
	assert.True(t, blocked)

	assert.False(t, d.Observe(rule, "user:1")) // クールダウン中は再発火しない
	assert.False(t, d.Observe(rule, "user:2")) // 他のユーザーには影響しない
	_, blocked = d.Blocked(rule, "user:2")
	assert.False(t, blocked)
}
