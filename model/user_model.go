package model

import "time"

// User はFirebase Authenticationで認証されたユーザーのアプリ内プロフィール情報。
// パスワード等の認証情報自体はFirebase側が保持するため、ここでは持たない。
type User struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	FirebaseUID string     `gorm:"uniqueIndex;size:128;not null" json:"firebase_uid"`
	Email       string     `gorm:"uniqueIndex;size:255;not null" json:"email"`
	Name        string     `gorm:"size:100;not null" json:"name"`
	AvatarURL   string     `gorm:"size:512" json:"avatar_url"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
	// LastActiveAt は自動ログアウト(非アクティブ検知)判定に使う。
	LastActiveAt *time.Time `json:"last_active_at"`
}

func (User) TableName() string { return "users" }
