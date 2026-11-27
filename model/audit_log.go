package model

import "time"

// AuditLog は監査ログ(いつ・誰が・何をしたか・結果)。リクエスト本文・トークン・パスワードなどは記録しない。
type AuditLog struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	UserID    *uint     `gorm:"index" json:"user_id,omitempty"`  // 未ログインなら null
	Type      string    `gorm:"size:20;not null" json:"type"`    // "http"(操作)/ "anomaly"(異常検知)/ "quota"(AI利用上限)
	Action    string    `gorm:"size:100;not null" json:"action"` // 例: "POST /api/products"(IDなどはルートの形で記録)
	// Category は操作の種類(auth/account/listing/purchase/like/message/ai/admin/security/other)。ログ画面の絞り込みとアイコンに使う。
	Category string `gorm:"size:20;not null;default:other" json:"category"`
	// Summary は操作の内容(日本語。例: 「商品を出品」)。
	Summary   string `gorm:"size:100;not null;default:''" json:"summary"`
	Status    int    `gorm:"not null" json:"status"` // HTTPステータス
	IP        string `gorm:"size:45" json:"ip"`
	UserAgent string `gorm:"size:200" json:"user_agent"`
	Detail    string `gorm:"size:255" json:"detail"`
}

func (AuditLog) TableName() string { return "audit_logs" }
