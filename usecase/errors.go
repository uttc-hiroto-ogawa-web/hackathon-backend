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
	// 退会済みのアカウント(ログイン・登録はできず、復旧(restore)だけが可能)
	ErrAccountDeleted = errors.New("account has been deleted")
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
