package model

import (
	"time"

	"hackathon-backend/secure"
)

// 管理者の権限。
const (
	// RoleOperator は管理運用者(管理者としての全権限)。
	RoleOperator = "operator"
	// RoleViewer は管理閲覧者(管理画面の閲覧だけ)。
	RoleViewer = "viewer"
)

// IsValidAdminRole は権限名が正しいか。
func IsValidAdminRole(role string) bool { return role == RoleOperator || role == RoleViewer }

// AdminRole は、ユーザーに付与された管理者権限。行が無いユーザーは一般ユーザー。
// 権限を users に持たせず別テーブルにしているのは、プロフィール更新などのAPIから、誤って・悪意で書き換えられないようにするため。
type AdminRole struct {
	UserID    uint      `gorm:"primaryKey" json:"user_id"`
	Role      string    `gorm:"size:20;not null" json:"role"`
	GrantedBy *uint     `json:"granted_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (AdminRole) TableName() string { return "admin_roles" }

// アクティビティ(操作ログ)のカテゴリ。
const (
	CategoryAuth     = "auth"
	CategoryAccount  = "account"
	CategoryListing  = "listing"
	CategoryPurchase = "purchase"
	CategoryLike     = "like"
	CategoryMessage  = "message"
	CategoryAI       = "ai"
	CategoryAdmin    = "admin"
	CategorySecurity = "security"
	CategoryOther    = "other"
)

// ActivityCategories は、ログ画面の絞り込みに使えるカテゴリ(順序は画面の表示順)。
var ActivityCategories = []string{
	CategoryAuth, CategoryAccount, CategoryListing, CategoryPurchase, CategoryLike,
	CategoryMessage, CategoryAI, CategoryAdmin, CategorySecurity, CategoryOther,
}

// IsValidActivityCategory はカテゴリ名が正しいか。
func IsValidActivityCategory(c string) bool {
	for _, v := range ActivityCategories {
		if v == c {
			return true
		}
	}
	return false
}

// Notice は運営からのお知らせ。特定のユーザー宛て(target_type=user)または全ユーザー宛て(all)。
// タイトルと本文は、他の文字列と同じく、保存時にHTMLエスケープ済み(画面では decodeEscaped して表示)。
type Notice struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Title        string    `gorm:"size:200;not null" json:"title"`
	Body         string    `gorm:"type:text;not null" json:"body"`
	TargetType   string    `gorm:"size:10;not null" json:"target_type"` // "all" | "user"
	TargetUserID *uint     `gorm:"index" json:"target_user_id,omitempty"`
	CreatedBy    uint      `gorm:"not null" json:"created_by"`
	SendEmail    bool      `gorm:"not null;default:false" json:"send_email"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
}

func (Notice) TableName() string { return "notices" }

// お知らせの宛先。
const (
	NoticeTargetAll  = "all"
	NoticeTargetUser = "user"
)

// NoticeRead は、ユーザーがお知らせを読んだ記録。
type NoticeRead struct {
	NoticeID uint      `gorm:"primaryKey"`
	UserID   uint      `gorm:"primaryKey"`
	ReadAt   time.Time `json:"read_at"`
}

func (NoticeRead) TableName() string { return "notice_reads" }

// EmailOutbox は、送信待ちのメール。送信が済んだら本文は消す(パスワード再設定のリンクなどを残さないため)。
type EmailOutbox struct {
	ID         uint64      `gorm:"primaryKey"`
	ToEmail    secure.Text `gorm:"type:varchar(512);not null"` // 宛先メールアドレスは個人情報なので暗号化して保存
	Subject    string      `gorm:"size:255;not null"`
	Body       string      `gorm:"type:text;not null"`
	Kind       string      `gorm:"size:20;not null"` // notice | password_reset | anomaly | admin_mfa
	Status     string      `gorm:"size:10;not null;default:pending;index"`
	Attempts   int         `gorm:"not null;default:0"`
	LastError  string      `gorm:"size:255"`
	ClaimedAt  *time.Time  `json:"-"`
	ClaimToken string      `gorm:"size:40"`
	CreatedAt  time.Time   `gorm:"index"`
	SentAt     *time.Time
}

func (EmailOutbox) TableName() string { return "email_outbox" }

// メール送信待ちの状態。
const (
	EmailPending = "pending"
	EmailSending = "sending"
	EmailSent    = "sent"
	EmailFailed  = "failed"
)

// SystemSetting はサイト全体の設定(メンテナンスモードなど)。
type SystemSetting struct {
	Key       string    `gorm:"primaryKey;size:50"`
	Value     string    `gorm:"type:text;not null"`
	UpdatedBy *uint     `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (SystemSetting) TableName() string { return "system_settings" }

// AdminMFAChallenge は、管理画面のログインで本人に送ったメールの認証コード(1回限り)。
// コードそのものは保存せず、ソルトつきのハッシュだけを保存する。
type AdminMFAChallenge struct {
	ID         uint64    `gorm:"primaryKey"`
	UserID     uint      `gorm:"not null;index:idx_mfa_user_created,priority:1"`
	CodeHash   string    `gorm:"size:64;not null"`
	Salt       string    `gorm:"size:32;not null"`
	Attempts   int       `gorm:"not null;default:0"`
	ExpiresAt  time.Time `gorm:"not null"`
	ConsumedAt *time.Time
	IP         string    `gorm:"size:64"`
	CreatedAt  time.Time `gorm:"index:idx_mfa_user_created,priority:2"`
}

func (AdminMFAChallenge) TableName() string { return "admin_mfa_challenges" }

// AdminSession は、メールコードの確認を終えた管理画面のセッション。
// トークンそのものは保存せず、SHA-256のハッシュだけを保存する。
type AdminSession struct {
	ID         uint64 `gorm:"primaryKey"`
	UserID     uint   `gorm:"not null;index"`
	TokenHash  string `gorm:"size:64;not null;uniqueIndex"`
	IP         string `gorm:"size:64"`
	CreatedAt  time.Time
	LastSeenAt time.Time `gorm:"not null"`
	ExpiresAt  time.Time `gorm:"not null"`
	RevokedAt  *time.Time
	// ReauthAuthTime は、重要な操作の再ログインで、すでに使われたFirebaseの認証時刻(UNIX秒)。
	// これより新しい再ログインでないと、次の重要な操作は通らない(1回の再ログインで、1つの操作だけ)。
	ReauthAuthTime int64 `gorm:"not null;default:0"`
}

func (AdminSession) TableName() string { return "admin_sessions" }
