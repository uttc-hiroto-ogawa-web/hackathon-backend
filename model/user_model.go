package model

import "time"

// User はFirebase Authenticationで認証されたユーザーのアプリ内プロフィール情報。
// パスワード等の認証情報自体はFirebase側が保持するため、ここでは持たない。
//
// 注意: このstructをそのままJSONにするのは「本人向け」(/api/users/me)のみ。
// 他ユーザーに見せる場合は PublicUser を使い、メール・住所・年齢を漏らさないこと。
type User struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	FirebaseUID string     `gorm:"uniqueIndex;size:128;not null" json:"-"`
	Email       string     `gorm:"uniqueIndex;size:255;not null" json:"email"`
	Username    string     `gorm:"size:10;not null;default:''" json:"username"`
	Name        string     `gorm:"size:100;not null;default:''" json:"name"`
	Furigana    string     `gorm:"size:100;not null;default:''" json:"furigana"`
	Age         int        `gorm:"not null;default:0" json:"age"`
	Address     string     `gorm:"size:255;not null;default:''" json:"address"`
	AvatarURL   string     `gorm:"size:512" json:"avatar_url"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	LastLoginAt *time.Time `json:"last_login_at"`
	// LastActiveAt は自動ログアウト(非アクティブ検知)判定に使う。
	LastActiveAt *time.Time `json:"last_active_at"`
}

func (User) TableName() string { return "users" }

// PublicUser は他ユーザーに公開してよい最小限の情報。
type PublicUser struct {
	ID        uint   `json:"id"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatar_url"`
}

// ToPublic は公開用のビューに変換する。
func (u User) ToPublic() PublicUser {
	return PublicUser{ID: u.ID, Username: u.Username, AvatarURL: u.AvatarURL}
}
