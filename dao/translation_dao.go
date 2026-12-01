package dao

import "hackathon-backend/model"

// TranslationDAO は、翻訳ルール・自動翻訳を禁止するページ・人が確認済みの翻訳・翻訳結果の保存を扱う。
type TranslationDAO interface {
	// ルール(全件を置き換える。1つのトランザクション)
	ListRules() ([]model.TranslationRule, error)
	ReplaceRules(rules []model.TranslationRule) error
	// 自動翻訳を禁止するページ(全件を置き換える)
	ListPages() ([]model.NoAutoTranslatePage, error)
	ReplacePages(patterns []string) error
	// 人が確認済みの翻訳
	ListManual(limit int) ([]model.ManualTranslation, error)
	CountManual() (int64, error)
	UpsertManual(m *model.ManualTranslation) error
	DeleteManual(id uint) (bool, error)
	// FindManual は、言語 lang・原文のハッシュ hash の翻訳(範囲違いも含め、すべて)。
	FindManual(lang string, hashes []string) ([]model.ManualTranslation, error)
	// 画面の文言の翻訳結果
	GetCache(hashes []string) (map[string]string, error)
	PutCache(rows []model.TranslationCache) error
	// DeleteCacheOtherThan は、ルールの版が version ではない保存結果を消す。
	DeleteCacheOtherThan(version int64) error
	CountCache() (int64, error)
}
