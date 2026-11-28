package dao

import (
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// AuditDAO は監査ログの保存。
type AuditDAO interface {
	InsertBatch(logs []model.AuditLog) error
	DeleteOlderThan(t time.Time) (int64, error)
}

type auditDAO struct{ db *gorm.DB }

func NewAuditDAO(db *gorm.DB) AuditDAO { return &auditDAO{db: db} }

func (d *auditDAO) InsertBatch(logs []model.AuditLog) error {
	if len(logs) == 0 {
		return nil
	}
	return d.db.Create(&logs).Error
}

// DeleteOlderThan は t より古い操作ログを削除する。長いロックでほかの処理を止めないよう、5000件ずつ消す。
func (d *auditDAO) DeleteOlderThan(t time.Time) (int64, error) {
	var total int64
	for {
		res := d.db.Exec(`DELETE FROM audit_logs WHERE created_at < ? ORDER BY id ASC LIMIT 5000`, t)
		if res.Error != nil {
			return total, res.Error
		}
		total += res.RowsAffected
		if res.RowsAffected < 5000 {
			return total, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
}
