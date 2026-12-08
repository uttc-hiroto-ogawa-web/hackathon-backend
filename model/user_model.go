package model

import (
	"time"

	"hackathon-backend/secure"
)

// User はFirebase Authenticationで認証されたユーザーのアプリ内プロフィール情報。
// パスワード等の認証情報自体はFirebase側が保持するため、ここでは持たない。
//
// 注意: このstructをそのままJSONにするのは「本人向け」(/api/users/me)のみ。
// 他ユーザーに見せる場合は PublicUser を使い、メール・住所・年齢を漏らさないこと。
type User struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	FirebaseUID string `gorm:"uniqueIndex;size:128;not null" json:"-"`
	// ---- 個人情報(DBには暗号化して保存。secure.Text / secure.Int が書込み時に暗号化、読出し時に復号する) ----
	// 暗号文は平文より長いので、列の長さは余裕をもたせる。
	Email    secure.Text `gorm:"type:varchar(512);not null" json:"email"`
	Username secure.Text `gorm:"type:varchar(512);not null" json:"username"`
	Name     secure.Text `gorm:"type:varchar(512);not null" json:"name"`
	Furigana secure.Text `gorm:"type:varchar(512);not null" json:"furigana"`
	Age      secure.Int  `gorm:"type:varchar(255);not null" json:"age"`
	Address  secure.Text `gorm:"type:varchar(512);not null" json:"address"`
	// EmailHash / UsernameHash は完全一致検索用の鍵つきハッシュ(HMAC-SHA256)。値そのものは入っていない。
	// Create/Update のときに SyncBlindIndexes で更新する(DAOが呼ぶ)。
	EmailHash    string     `gorm:"type:char(64);not null;default:'';index:idx_users_email_hash" json:"-"`
	UsernameHash string     `gorm:"type:char(64);not null;default:'';index:idx_users_username_hash" json:"-"`
	AvatarURL    string     `gorm:"size:512" json:"avatar_url"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	// LastActiveAt は自動ログアウト(非アクティブ検知)判定に使う。
	LastActiveAt *time.Time `json:"last_active_at"`
	// SalesSeenAt は、出品者がマイページの「売れた商品」を最後に確認した時刻。
	// これより後に売れた商品があれば、ヘッダーのマイページ欄に「新着」マークを出す。本人にも返さない。
	SalesSeenAt *time.Time `json:"-"`
	// DeletedAt は退会(アカウント削除)した時刻。行は削除せず印だけ付ける(論理削除)。
	// 退会してもトークの履歴・購入履歴・いいね数などは変えず、相手側から取引を確認できるようにするため。
	// 退会中はこのアカウントではログインできない(復旧すると nil に戻る)。
	DeletedAt *time.Time `json:"-"`
	// Status は利用状況(active: 利用中 / suspended: 運営により停止中)。停止中はログインもAPIの利用もできない。
	// 退会は DeletedAt で表す(利用者自身の退会と、運営による退会の両方)。
	Status string `gorm:"size:20;not null;default:active" json:"-"`
	// DeletedByAdmin は、運営が退会処理したこと。この場合、利用者自身では復旧(restore)できない。
	DeletedByAdmin bool `gorm:"not null;default:false" json:"-"`
}

// 利用状況(User.Status)の値。
const (
	UserStatusActive    = "active"
	UserStatusSuspended = "suspended"
)

// IsSuspended は運営によりアカウントが停止されているか。
func (u User) IsSuspended() bool { return u.Status == UserStatusSuspended }

// IsDeleted は退会済みかどうか。
func (u User) IsDeleted() bool { return u.DeletedAt != nil }

func (User) TableName() string { return "users" }

// SyncBlindIndexes は、メールアドレスとユーザー名から検索用ハッシュ列を作り直す。保存の前に必ず呼ぶ。
func (u *User) SyncBlindIndexes() error {
	eh, err := secure.BlindIndex(secure.PurposeEmail, string(u.Email))
	if err != nil {
		return err
	}
	uh, err := secure.BlindIndex(secure.PurposeUsername, string(u.Username))
	if err != nil {
		return err
	}
	u.EmailHash, u.UsernameHash = eh, uh
	return nil
}

// PublicUser は他ユーザーに公開してよい最小限の情報。
type PublicUser struct {
	ID        uint   `json:"id"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatar_url"`
	// IsDeleted は退会済みのユーザー(画面では「退会済み」と表示する。プロフィール画像は公開しない)。
	IsDeleted bool `json:"is_deleted"`
}

// ToPublic は公開用のビューに変換する。
func (u User) ToPublic() PublicUser {
	if u.IsDeleted() {
		return PublicUser{ID: u.ID, Username: string(u.Username), IsDeleted: true}
	}
	return PublicUser{ID: u.ID, Username: string(u.Username), AvatarURL: u.AvatarURL}
}

// UserAvatar はユーザーがアップロードしたプロフィール画像の実体(DBのMEDIUMBLOBに保存)。
// 配信は GET /api/profiles/:id/avatar。
type UserAvatar struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	UserID    uint      `gorm:"uniqueIndex;not null" json:"-"`
	MimeType  string    `gorm:"size:50;not null" json:"-"`
	Data      []byte    `gorm:"type:mediumblob;not null" json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (UserAvatar) TableName() string { return "user_avatars" }
