package model

import "time"

// TranslationRule は、管理画面で設定する翻訳ルール(DeepLの用語集・カスタムルール、翻訳しない語、非表示語)。
//
//	kind=term        lang=翻訳先(en/zh/ko)  source=日本語の語   target=訳
//	kind=keep        lang="*"(すべて)        source=翻訳しない語
//	kind=hidden      lang=その語の言語(ja/en/zh/ko) source=非表示語(表示・翻訳では「**」にする)
//	kind=instruction lang=翻訳先            source=見出し       target=DeepLへの指示の本文
type TranslationRule struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Kind      string    `gorm:"size:16;not null" json:"kind"`
	Lang      string    `gorm:"size:8;not null" json:"lang"`
	Source    string    `gorm:"column:source_term;size:100;not null" json:"source"`
	Target    string    `gorm:"column:target_term;size:300;not null" json:"target"`
	CreatedBy *uint     `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (TranslationRule) TableName() string { return "translation_rules" }

// NoAutoTranslatePage は、自動翻訳(DeepL)を使わないページのパターン。
// このページでは、人が確認済みの翻訳(ManualTranslation)だけを表示する。
type NoAutoTranslatePage struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Pattern   string    `gorm:"size:100;not null;uniqueIndex:uq_no_auto_pattern" json:"pattern"`
	CreatedAt time.Time `json:"created_at"`
}

func (NoAutoTranslatePage) TableName() string { return "translation_no_auto_pages" }

// ManualTranslation は、人が確認済みの翻訳文(自動翻訳を禁止したページで表示する)。
// 原文は、画面の文言そのもの(日本語)。Scope はページのパターン、「*」ならどの禁止ページでも使う。
type ManualTranslation struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Scope      string    `gorm:"size:100;not null" json:"scope"`
	Lang       string    `gorm:"size:8;not null" json:"lang"`
	SourceHash string    `gorm:"size:64;not null" json:"-"`
	SourceText string    `gorm:"type:text;not null" json:"source_text"`
	Translated string    `gorm:"type:text;not null" json:"translated_text"`
	UpdatedBy  *uint     `json:"updated_by,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (ManualTranslation) TableName() string { return "translation_manual" }

// TranslationCache は、画面の文言(コードに書かれた文)のDeepL翻訳結果の保存。利用者が入力した文章は保存しない。
// ルールを変更すると RulesVersion が変わり、古い結果は使われなくなる(削除される)。
type TranslationCache struct {
	Hash         string    `gorm:"primaryKey;size:64" json:"-"`
	Lang         string    `gorm:"size:8;not null" json:"-"`
	RulesVersion int64     `gorm:"not null;index:idx_translation_cache_version" json:"-"`
	Text         string    `gorm:"type:text;not null" json:"-"`
	CreatedAt    time.Time `json:"-"`
}

func (TranslationCache) TableName() string { return "translation_cache" }
