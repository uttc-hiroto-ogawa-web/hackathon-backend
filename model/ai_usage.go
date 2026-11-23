package model

import "time"

// AIUsageDaily は、ユーザーごと・日ごとのAI利用量(Geminiのトークン数の合計)。日の区切りは日本時間。
type AIUsageDaily struct {
	UserID    uint      `gorm:"primaryKey" json:"user_id"`
	UsageDate string    `gorm:"primaryKey;size:10" json:"usage_date"` // YYYY-MM-DD
	Tokens    int64     `gorm:"not null;default:0" json:"tokens"`
	Calls     int       `gorm:"not null;default:0" json:"calls"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (AIUsageDaily) TableName() string { return "ai_usage_daily" }
