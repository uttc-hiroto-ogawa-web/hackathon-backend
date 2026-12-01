package dao

import (
	"hackathon-backend/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type translationDAO struct{ db *gorm.DB }

func NewTranslationDAO(db *gorm.DB) TranslationDAO { return &translationDAO{db: db} }

func (d *translationDAO) ListRules() ([]model.TranslationRule, error) {
	var rows []model.TranslationRule
	err := d.db.Order("kind ASC, lang ASC, source_term ASC").Find(&rows).Error
	return rows, err
}

func (d *translationDAO) ReplaceRules(rules []model.TranslationRule) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("1 = 1").Delete(&model.TranslationRule{}).Error; err != nil {
			return err
		}
		if len(rules) == 0 {
			return nil
		}
		return tx.CreateInBatches(&rules, 200).Error
	})
}

func (d *translationDAO) ListPages() ([]model.NoAutoTranslatePage, error) {
	var rows []model.NoAutoTranslatePage
	err := d.db.Order("pattern ASC").Find(&rows).Error
	return rows, err
}

func (d *translationDAO) ReplacePages(patterns []string) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("1 = 1").Delete(&model.NoAutoTranslatePage{}).Error; err != nil {
			return err
		}
		if len(patterns) == 0 {
			return nil
		}
		rows := make([]model.NoAutoTranslatePage, 0, len(patterns))
		for _, p := range patterns {
			rows = append(rows, model.NoAutoTranslatePage{Pattern: p})
		}
		return tx.Create(&rows).Error
	})
}

func (d *translationDAO) ListManual(limit int) ([]model.ManualTranslation, error) {
	var rows []model.ManualTranslation
	err := d.db.Order("`scope` ASC, lang ASC, id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (d *translationDAO) CountManual() (int64, error) {
	var n int64
	err := d.db.Model(&model.ManualTranslation{}).Count(&n).Error
	return n, err
}

// UpsertManual は (scope, lang, 原文) が同じ行があれば翻訳文を更新し、無ければ追加する。
func (d *translationDAO) UpsertManual(m *model.ManualTranslation) error {
	return d.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "scope"}, {Name: "lang"}, {Name: "source_hash"}},
		DoUpdates: clause.AssignmentColumns([]string{"source_text", "translated", "updated_by", "updated_at"}),
	}).Create(m).Error
}

func (d *translationDAO) DeleteManual(id uint) (bool, error) {
	res := d.db.Delete(&model.ManualTranslation{}, id)
	return res.RowsAffected > 0, res.Error
}

func (d *translationDAO) FindManual(lang string, hashes []string) ([]model.ManualTranslation, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	var rows []model.ManualTranslation
	err := d.db.Where("lang = ? AND source_hash IN ?", lang, hashes).Find(&rows).Error
	return rows, err
}

func (d *translationDAO) GetCache(hashes []string) (map[string]string, error) {
	out := map[string]string{}
	if len(hashes) == 0 {
		return out, nil
	}
	var rows []model.TranslationCache
	if err := d.db.Where("hash IN ?", hashes).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Hash] = r.Text
	}
	return out, nil
}

func (d *translationDAO) PutCache(rows []model.TranslationCache) error {
	if len(rows) == 0 {
		return nil
	}
	// 同時に同じ文言を保存しようとしても失敗にしない(先に入ったものを使う)
	return d.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 100).Error
}

func (d *translationDAO) DeleteCacheOtherThan(version int64) error {
	return d.db.Where("rules_version <> ?", version).Delete(&model.TranslationCache{}).Error
}

func (d *translationDAO) CountCache() (int64, error) {
	var n int64
	err := d.db.Model(&model.TranslationCache{}).Count(&n).Error
	return n, err
}
