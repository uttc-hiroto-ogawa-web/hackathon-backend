package ai

import (
	"context"
	"errors"
)

// ErrQuotaExceeded は、ユーザーの1日のAI利用上限(トークン)に達したことを表す。
var ErrQuotaExceeded = errors.New("ai: daily usage quota exceeded")

// Meter はユーザーごとのAI利用量(トークン)の確認と記録。実装は usecase 層(DBに日次で集計する)。
// GeminiClient は、呼び出しの前に Check、成功した呼び出しの後に Record を呼ぶ。
type Meter interface {
	// Check は、ユーザーの今日の利用量が上限に達していれば ErrQuotaExceeded を返す。
	Check(ctx context.Context, userID uint) error
	// Record は、実際に使ったトークン数を記録する(記録の失敗は呼び出し側の処理を止めない)。
	Record(ctx context.Context, userID uint, tokens int)
}

type ctxKey int

const (
	userKey ctxKey = iota
	essentialKey
)

// WithUserID は、AIの利用量を数える対象のユーザーをcontextに載せる(認証済みリクエストのミドルウェアが設定する)。
func WithUserID(ctx context.Context, userID uint) context.Context {
	return context.WithValue(ctx, userKey, userID)
}

// UserID はcontextのユーザーIDを返す。無ければ ok=false(その呼び出しは数えない・制限しない)。
func UserID(ctx context.Context) (uint, bool) {
	id, ok := ctx.Value(userKey).(uint)
	return id, ok && id != 0
}

// Essential は、上限に達していても実行する呼び出し(出品内容の審査など、安全のために必須のもの)であることを示す。
// 使った量は記録される(上限の判定に使われる)が、この呼び出し自体は止めない。
func Essential(ctx context.Context) context.Context {
	return context.WithValue(ctx, essentialKey, true)
}

func isEssential(ctx context.Context) bool {
	v, _ := ctx.Value(essentialKey).(bool)
	return v
}

// SetMeter は利用量の計測を設定する(未設定なら制限も記録もしない)。起動時に一度だけ呼ぶ。
func (c *GeminiClient) SetMeter(m Meter) { c.meter = m }

// estimateTokens は、応答に使用量が含まれなかったときの概算(リクエスト本文のバイト数 / 3 + 出力の上限の半分)。
// 過少に数えないよう、実測値が無いときは多めに見積もる。
func estimateTokens(payloadBytes int) int { return payloadBytes/3 + maxOutputTokens/2 }
