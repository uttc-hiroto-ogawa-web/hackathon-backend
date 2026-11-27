package dao

import (
	"errors"

	"hackathon-backend/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SettingsDAO はサイト全体の設定(キーと値)の保存。
type SettingsDAO interface {
	// Get は設定値。未設定なら found=false。
	Get(key string) (value string, found bool, err error)
	Set(key, value string, updatedBy uint) error
}

type settingsDAO struct{ db *gorm.DB }

func NewSettingsDAO(db *gorm.DB) SettingsDAO { return &settingsDAO{db: db} }

func (d *settingsDAO) Get(key string) (string, bool, error) {
	var row model.SystemSetting
	err := d.db.Where("`key` = ?", key).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.Value, true, nil
}

func (d *settingsDAO) Set(key, value string, updatedBy uint) error {
	by := updatedBy
	row := model.SystemSetting{Key: key, Value: value, UpdatedBy: &by}
	return d.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "updated_by", "updated_at"}),
	}).Create(&row).Error
}
