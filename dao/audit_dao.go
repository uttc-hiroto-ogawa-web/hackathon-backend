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

func (d *auditDAO) DeleteOlderThan(t time.Time) (int64, error) {
	res := d.db.Where("created_at < ?", t).Delete(&model.AuditLog{})
	return res.RowsAffected, res.Error
}
