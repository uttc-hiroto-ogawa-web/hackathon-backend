package usecase

import "errors"

// 業務エラー。controller層が errors.Is / errors.As でHTTPステータスへ変換する。
var (
	ErrUserNotFound        = errors.New("user not found")
	ErrUserNotRegistered   = errors.New("user is not registered")
	ErrAlreadyRegistered   = errors.New("user is already registered")
	ErrSessionTimeout      = errors.New("session expired due to inactivity")
	ErrProductNotFound     = errors.New("product not found")
	ErrForbidden           = errors.New("forbidden: not the owner of this resource")
	ErrProductNotOnSale    = errors.New("product is not available for sale")
	ErrCannotBuyOwnProduct = errors.New("cannot purchase your own product")
	ErrAlreadyPurchased    = errors.New("product has already been purchased")
	ErrProductSold         = errors.New("sold products cannot be modified")
	ErrAIUnavailable       = errors.New("AI service is not available")
	// 出品の審査(AI)を実行できなかった。安全側に倒して出品を受け付けない(MODERATION_FAIL_OPEN=trueで緩和できる)
	ErrModerationUnavailable = errors.New("listing moderation is unavailable")
	// 価格分布: 取得元(楽天・Yahoo!)の認証情報が未設定 / 画像照合(AI)が使えない
	ErrPriceNotConfigured = errors.New("price sources are not configured")
	ErrPriceUnavailable   = errors.New("price distribution is unavailable")
	// 商品動画
	ErrVideoUnavailable      = errors.New("video processing is not available") // ffmpegが使えない等
	ErrVideoBusy             = errors.New("video processing is busy")
	ErrVideoAIFailed         = errors.New("video analysis by AI failed")
	ErrVideoAttemptsExceeded = errors.New("video shortening attempts exceeded")
	ErrVideoDraftNotFound    = errors.New("video draft not found or expired")
	ErrVideoNotFound         = errors.New("video not found")
	// 退会済みのアカウント(ログイン・登録はできず、復旧(restore)だけが可能)
	ErrAccountDeleted = errors.New("account has been deleted")
	// 運営により停止されているアカウント(ログイン・APIの利用ができない)
	ErrAccountSuspended = errors.New("account is suspended")
	// 運営が退会処理したアカウントは、利用者自身では復旧できない
	ErrWithdrawnByAdmin = errors.New("account was withdrawn by an administrator")
	// 管理画面
	ErrAdminForbidden       = errors.New("administrator permission is required")
	ErrLastOperator         = errors.New("at least one operator is required")
	ErrChangeSelf           = errors.New("administrators cannot change their own account or role here")
	ErrTargetIsAdmin        = errors.New("administrator accounts cannot be changed here; remove the role first")
	ErrNoPasswordProvider   = errors.New("this account does not use a password")
	ErrMailNotConfigured    = errors.New("mail is not configured")
	ErrMessageNotFound      = errors.New("message not found")
	ErrNoticeTargetNotFound = errors.New("notice target user not found")
	// 翻訳設定(Phase 15): 確認済みの翻訳が見つからない
	ErrTranslationNotFound = errors.New("translation entry not found")
	// 出品中(未売却)の商品が残っているため退会できない
	ErrHasActiveListings = errors.New("account has active listings")
)

// ValidationError は入力値の検証エラー。どの項目が不正かをフロントへ返すために Field を持つ。
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }

func invalid(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}

// ProhibitedError は、出品が禁止対象(薬物・危険物・人権侵害など)と判定されたことを表す。
type ProhibitedError struct {
	// Category は判定の分類(drugs/weapons/hazardous/human_rights/adult/fraud/other_illegal)
	Category string
}

func (e *ProhibitedError) Error() string { return "prohibited item: " + e.Category }

// prohibitedLabels は分類を利用者向けの日本語にしたもの(AIの生の出力は利用者に返さない)。
var prohibitedLabels = map[string]string{
	"drugs":         "薬物",
	"weapons":       "武器",
	"hazardous":     "危険物",
	"human_rights":  "人権を侵害するもの",
	"adult":         "成人向けのもの",
	"fraud":         "詐欺・偽造に関わるもの",
	"other_illegal": "法令・規約に違反するもの",
}

// Label は利用者向けの分類名。
func (e *ProhibitedError) Label() string {
	if l, ok := prohibitedLabels[e.Category]; ok {
		return l
	}
	return prohibitedLabels["other_illegal"]
}

// 管理画面のメールコード認証(Phase 14)。
var (
	// ErrAdminMFARequired は、管理画面のセッション(メールコードの確認済み)が無い・期限切れ・失効していること。
	ErrAdminMFARequired = errors.New("admin mfa required")
	// ErrMFACodeInvalid は、コードが違う・期限切れ・試行回数の超過(どれなのかは区別して教えない)。
	ErrMFACodeInvalid = errors.New("mfa code invalid")
	// ErrMFACooldown は、コードの再送が早すぎること。ErrMFATooMany は、1時間あたりの送信回数の超過。
	ErrMFACooldown = errors.New("mfa resend cooldown")
	ErrMFATooMany  = errors.New("mfa too many codes")
	// ErrAdminPasswordRequired は、メール/パスワードでログインできないアカウントは、管理画面を使えないこと(再ログインに必要)。
	ErrAdminPasswordRequired = errors.New("admin requires password login")
)
