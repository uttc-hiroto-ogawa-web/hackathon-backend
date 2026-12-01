package controller

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"hackathon-backend/ai"
	"hackathon-backend/middleware"
	"hackathon-backend/model"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

func parseUintParam(c *gin.Context, name string) (uint, error) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, err
	}
	return uint(v), nil
}

// parsePaging はpage/limitクエリを読む。不正値は0になり、DAO側で既定値に丸められる。
func parsePaging(c *gin.Context, defaultLimit int) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(defaultLimit)))
	return page, limit
}

// bindProductSearch はクエリの検索条件を検証して読み取る。不正なら400を返して false を返す。
// 全ての商品リスト(トップ・出品者ページ・マイページ)で共通に使う。
func bindProductSearch(c *gin.Context) (model.ProductSearch, bool) {
	search, err := usecase.ParseProductSearch(usecase.RawProductSearch{
		Keyword:    c.Query("keyword"),
		Exclude:    c.Query("exclude"),
		Category:   c.Query("category"),
		Condition:  c.Query("condition"),
		MinPrice:   c.Query("min_price"),
		MaxPrice:   c.Query("max_price"),
		ListedFrom: c.Query("listed_from"),
		ListedTo:   c.Query("listed_to"),
		Sort:       c.Query("sort"),
		Order:      c.Query("order"),
	})
	if err != nil {
		writeUsecaseError(c, err)
		return model.ProductSearch{}, false
	}
	return search, true
}

func requireUserID(c *gin.Context) (uint, bool) {
	id, ok := middleware.CurrentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
	}
	return id, ok
}

// writeUsecaseError は業務エラーをHTTPレスポンスへ変換する。
// 想定外のエラー(DB障害など)は詳細をログにのみ残し、クライアントには汎用メッセージを返す。
func writeUsecaseError(c *gin.Context, err error) {
	var ve *usecase.ValidationError
	var pe *usecase.ProhibitedError
	switch {
	case errors.As(err, &ve):
		c.JSON(http.StatusBadRequest, gin.H{"error": ve.Message, "code": "VALIDATION_ERROR", "field": ve.Field})
	case errors.Is(err, usecase.ErrUserNotRegistered):
		c.JSON(http.StatusNotFound, gin.H{"error": "user is not registered", "code": middleware.CodeUserNotRegistered})
	case errors.Is(err, usecase.ErrAlreadyRegistered):
		c.JSON(http.StatusConflict, gin.H{"error": "user is already registered", "code": "USER_ALREADY_REGISTERED"})
	case errors.Is(err, usecase.ErrAccountDeleted):
		c.JSON(http.StatusForbidden, gin.H{"error": "このアカウントは退会済みです。", "code": middleware.CodeAccountDeleted})
	case errors.Is(err, usecase.ErrAccountSuspended):
		c.JSON(http.StatusForbidden, gin.H{"error": "このアカウントは運営により停止されています。", "code": middleware.CodeAccountSuspended})
	case errors.Is(err, usecase.ErrWithdrawnByAdmin):
		c.JSON(http.StatusForbidden, gin.H{"error": "このアカウントは運営により退会処理されたため、復旧できません。", "code": "ACCOUNT_WITHDRAWN_BY_ADMIN"})
	case errors.Is(err, usecase.ErrAdminForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "この操作を行う権限がありません。", "code": "ADMIN_ONLY"})
	case errors.Is(err, usecase.ErrLastOperator):
		c.JSON(http.StatusConflict, gin.H{"error": "管理運用者が1人もいなくなるため、変更できません。", "code": "LAST_OPERATOR"})
	case errors.Is(err, usecase.ErrChangeSelf):
		c.JSON(http.StatusConflict, gin.H{"error": "自分自身のアカウント・権限は、ここから変更できません。", "code": "CHANGE_SELF"})
	case errors.Is(err, usecase.ErrTargetIsAdmin):
		c.JSON(http.StatusConflict, gin.H{"error": "管理者のアカウントは、ここから変更できません。先に管理者権限を外してください。", "code": "TARGET_IS_ADMIN"})
	case errors.Is(err, usecase.ErrNoPasswordProvider):
		c.JSON(http.StatusConflict, gin.H{"error": "このアカウントはパスワードを使わないログイン(Google・Appleなど)のため、パスワードを再設定できません。", "code": "NO_PASSWORD_PROVIDER"})
	case errors.Is(err, usecase.ErrMailNotConfigured):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "メールの送信が設定されていないため、実行できません。", "code": "MAIL_NOT_CONFIGURED"})
	case errors.Is(err, usecase.ErrAdminMFARequired):
		c.JSON(http.StatusUnauthorized, gin.H{"error": "管理画面のメール認証が必要です。", "code": "ADMIN_MFA_REQUIRED"})
	case errors.Is(err, usecase.ErrMFACodeInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": "認証コードが正しくないか、有効期限が切れています。コードを再送してやり直してください。", "code": "MFA_CODE_INVALID"})
	case errors.Is(err, usecase.ErrMFACooldown):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "認証コードの再送は、前回から1分以上あけてください。", "code": "MFA_COOLDOWN"})
	case errors.Is(err, usecase.ErrMFATooMany):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "認証コードの送信回数が上限に達しました。しばらくしてからやり直してください。", "code": "MFA_TOO_MANY"})
	case errors.Is(err, usecase.ErrAdminPasswordRequired):
		c.JSON(http.StatusConflict, gin.H{"error": "管理画面を使うには、メールアドレスとパスワードでログインできるアカウントが必要です。", "code": "ADMIN_PASSWORD_REQUIRED"})
	case errors.Is(err, usecase.ErrTranslationNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "指定の翻訳が見つかりません。", "code": "TRANSLATION_NOT_FOUND"})
	case errors.Is(err, usecase.ErrMessageNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "メッセージが見つかりません。", "code": "MESSAGE_NOT_FOUND"})
	case errors.Is(err, usecase.ErrNoticeTargetNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "宛先のユーザーが見つかりません。", "code": "NOTICE_TARGET_NOT_FOUND"})
	case errors.Is(err, usecase.ErrHasActiveListings):
		c.JSON(http.StatusConflict, gin.H{"error": "出品中の商品があります。先に出品を取り消してから退会してください。", "code": "HAS_ACTIVE_LISTINGS"})
	case errors.Is(err, usecase.ErrSessionTimeout):
		c.JSON(http.StatusUnauthorized, gin.H{"error": "session expired due to inactivity", "code": middleware.CodeSessionTimeout})
	case errors.Is(err, usecase.ErrUserNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
	case errors.Is(err, usecase.ErrProductNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
	case errors.Is(err, usecase.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "you do not own this resource"})
	case errors.Is(err, usecase.ErrCannotBuyOwnProduct):
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot purchase your own product"})
	case errors.Is(err, usecase.ErrAlreadyPurchased):
		c.JSON(http.StatusConflict, gin.H{"error": "この商品はすでに購入されています。", "code": "PRODUCT_ALREADY_PURCHASED"})
	case errors.Is(err, usecase.ErrProductNotOnSale):
		c.JSON(http.StatusConflict, gin.H{"error": "この商品は現在購入できません。", "code": "PRODUCT_NOT_ON_SALE"})
	case errors.Is(err, usecase.ErrProductSold):
		c.JSON(http.StatusConflict, gin.H{"error": "購入済みの商品は変更・削除できません。", "code": "PRODUCT_SOLD"})
	case errors.As(err, &pe):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":    "不適切な商品です。(" + pe.Label() + "に該当する可能性があるため、出品できません。)",
			"code":     "PRODUCT_PROHIBITED",
			"category": pe.Category,
		})
	case errors.Is(err, usecase.ErrPriceNotConfigured):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "価格の取得元が設定されていないため、価格分布を表示できません。", "code": "PRICE_NOT_CONFIGURED"})
	case errors.Is(err, usecase.ErrPriceUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "価格分布を作成できませんでした。時間をおいて再度お試しください。", "code": "PRICE_UNAVAILABLE"})
	case errors.Is(err, usecase.ErrModerationUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "現在、出品内容の審査ができません。時間をおいて再度お試しください。",
			"code":  "MODERATION_UNAVAILABLE",
		})
	case errors.Is(err, ai.ErrQuotaExceeded):
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": "本日のAI機能の利用上限に達しました。明日(0時を過ぎてから)またお試しください。",
			"code":  "AI_QUOTA_EXCEEDED",
		})
	case errors.Is(err, usecase.ErrAIUnavailable):
		// 機能ごとの503には必ずcodeを付ける(フロントは「code無しの503」だけをサイト全体の障害として全画面表示する)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI機能は現在利用できません。", "code": "AI_UNAVAILABLE"})
	case errors.Is(err, usecase.ErrVideoUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "動画の処理機能は現在利用できません。", "code": "VIDEO_UNAVAILABLE"})
	case errors.Is(err, usecase.ErrVideoBusy):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "動画の処理が混み合っています。しばらく待ってから、もう一度お試しください。", "code": "VIDEO_BUSY"})
	case errors.Is(err, usecase.ErrVideoAIFailed):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AIによる動画の短縮に失敗しました。時間をおいて、もう一度お試しください。(回数は消費されません)", "code": "VIDEO_AI_FAILED"})
	case errors.Is(err, usecase.ErrVideoAttemptsExceeded):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "動画の短縮は、最初の1回と追加の2回までです。これ以上は依頼できません。", "code": "VIDEO_ATTEMPTS_EXCEEDED"})
	case errors.Is(err, usecase.ErrVideoDraftNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "短縮した動画の保管期限が切れたか、見つかりません。もう一度、動画を短縮してください。", "code": "VIDEO_DRAFT_NOT_FOUND"})
	case errors.Is(err, usecase.ErrVideoNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "video not found"})
	default:
		log.Printf("[error] %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}
