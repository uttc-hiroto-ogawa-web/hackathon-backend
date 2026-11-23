package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// AIUsageDAO はユーザーごとの日次AI利用量(トークン)の保存。
type AIUsageDAO interface {
	// Used は、その日の利用トークン数(記録が無ければ0)。
	Used(userID uint, date string) (int64, error)
	// Add は、その日の利用量にトークンと呼び出し回数を加算する(同時実行でも加算が失われないよう、DB側で加算する)。
	Add(userID uint, date string, tokens int64) error
	// DeleteOlderThan は、指定の日付より前の記録を削除する(古い集計を残さない)。
	DeleteOlderThan(date string) error
}

type aiUsageDAO struct{ db *gorm.DB }

func NewAIUsageDAO(db *gorm.DB) AIUsageDAO { return &aiUsageDAO{db: db} }

func (d *aiUsageDAO) Used(userID uint, date string) (int64, error) {
	var row model.AIUsageDaily
	err := d.db.Where("user_id = ? AND usage_date = ?", userID, date).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return row.Tokens, nil
}

func (d *aiUsageDAO) Add(userID uint, date string, tokens int64) error {
	// 値はすべてプレースホルダで渡す(文字列を連結しない)
	return d.db.Exec(
		`INSERT INTO ai_usage_daily (user_id, usage_date, tokens, calls, updated_at)
		 VALUES (?, ?, ?, 1, ?)
		 ON DUPLICATE KEY UPDATE tokens = tokens + VALUES(tokens), calls = calls + 1, updated_at = VALUES(updated_at)`,
		userID, date, tokens, time.Now(),
	).Error
}

func (d *aiUsageDAO) DeleteOlderThan(date string) error {
	return d.db.Where("usage_date < ?", date).Delete(&model.AIUsageDaily{}).Error
}
