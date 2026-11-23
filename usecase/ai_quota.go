package usecase

import (
	"context"
	"log"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/dao"
)

// ---- 1商品の出品でかかるAI利用量の上限(トークン)と、1日の利用上限 ----
//
// 1日の上限 = 「1商品の出品で、AIを最大限使った場合のトークン数」 × AIListingMultiplier(=3商品分)。
// 「最大限」は、出品フォーム上でAIを使える回数の上限(サーバー側で制限している回数)に、
// 1回あたりのトークン数の見積もりを掛けて求める。実際の利用量はGeminiの応答の usageMetadata の実測値で数える。
// 見積もりを変えたいときは、下の定数を直す(環境変数 AI_DAILY_TOKEN_LIMIT で上限そのものを上書きもできる)。
const (
	// 商品説明の生成: 1商品につき最大3回(作り直しを含む)× 約2,000トークン(入力+出力)
	budgetDescriptionCalls  = 3
	budgetDescriptionTokens = 2000
	// 商品名の事前チェック(入力中に確認する): 最大5回 × 約1,000トークン
	budgetTitleCheckCalls  = 5
	budgetTitleCheckTokens = 1000
	// 出品内容の審査(画像つき): 1回 × 約3,000トークン
	budgetModerationCalls  = 1
	budgetModerationTokens = 3000
	// 商品動画の短縮: 最初の1回+追加2回 = 3回 × 約11,000トークン(30秒の動画は約8,000トークン + 画像・指示・出力)
	budgetVideoCalls  = 3
	budgetVideoTokens = 11000
	// 価格分布: 2つのサイト × 候補100件÷10件ずつ = 20回 × 約15,000トークン(画像11枚 + 出力)
	budgetPriceCalls  = 20
	budgetPriceTokens = 15000

	// AIListingMultiplier は「何商品分の出品で使うAI」を1日の上限にするか。
	AIListingMultiplier = 3
)

// MaxAITokensPerListing は、1商品の出品で使いうるAIのトークン数の最大(見積もり)。
func MaxAITokensPerListing() int64 {
	return int64(budgetDescriptionCalls*budgetDescriptionTokens +
		budgetTitleCheckCalls*budgetTitleCheckTokens +
		budgetModerationCalls*budgetModerationTokens +
		budgetVideoCalls*budgetVideoTokens +
		budgetPriceCalls*budgetPriceTokens)
}

// DefaultAIDailyTokenLimit は、1ユーザーの1日のAI利用上限(トークン)の既定値。
func DefaultAIDailyTokenLimit() int64 { return MaxAITokensPerListing() * AIListingMultiplier }

// today は日本時間での今日の日付(YYYY-MM-DD)。日次の集計の区切りに使う。
func today(now time.Time) string { return now.In(jst).Format("2006-01-02") }

// AIUsageMeter は ai.Meter の実装。DBにユーザーごと・日ごとのトークン数を集計し、上限に達したら止める。
type AIUsageMeter struct {
	dao   dao.AIUsageDAO
	limit int64
	now   func() time.Time
}

func NewAIUsageMeter(d dao.AIUsageDAO, limit int64) *AIUsageMeter {
	if limit <= 0 {
		limit = DefaultAIDailyTokenLimit()
	}
	return &AIUsageMeter{dao: d, limit: limit, now: time.Now}
}

// Limit は1日の上限(トークン)。
func (m *AIUsageMeter) Limit() int64 { return m.limit }

// Remaining は、今日の残りトークン数(0以上)と、使用済みトークン数。
func (m *AIUsageMeter) Remaining(userID uint) (remaining, used int64, err error) {
	used, err = m.dao.Used(userID, today(m.now()))
	if err != nil {
		return 0, 0, err
	}
	remaining = m.limit - used
	if remaining < 0 {
		remaining = 0
	}
	return remaining, used, nil
}

// Check は ai.Meter。上限に達していれば ai.ErrQuotaExceeded。
// 集計を読めなかったとき(DB障害)は、AI機能を止めないために通す(利用量は記録されないので、障害の間だけ制限が弱まる)。
func (m *AIUsageMeter) Check(_ context.Context, userID uint) error {
	used, err := m.dao.Used(userID, today(m.now()))
	if err != nil {
		log.Printf("[ai-quota] failed to read usage: %v", err)
		return nil
	}
	if used >= m.limit {
		return ai.ErrQuotaExceeded
	}
	return nil
}

// Record は ai.Meter。
func (m *AIUsageMeter) Record(_ context.Context, userID uint, tokens int) {
	if tokens <= 0 {
		return
	}
	if err := m.dao.Add(userID, today(m.now()), int64(tokens)); err != nil {
		log.Printf("[ai-quota] failed to record usage: %v", err)
	}
}

var _ ai.Meter = (*AIUsageMeter)(nil)
