package router

import (
	"context"
	"log"
	"net/http"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/audit"
	"hackathon-backend/config"
	"hackathon-backend/controller"
	"hackathon-backend/dao"
	"hackathon-backend/mailer"
	"hackathon-backend/middleware"
	"hackathon-backend/pricing"
	"hackathon-backend/translate"
	"hackathon-backend/usecase"
	"hackathon-backend/video"

	firebaseauth "firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// NewRouter はレイヤードアーキテクチャの各層(DAO -> Usecase -> Controller)を組み立て、
// Ginのルーティングを設定して *gin.Engine を返す。
// geminiClient はADC認証込みで起動時(main.go)に初期化済みのもの。初期化に失敗した場合はnilで、
// その場合AI機能だけが503を返し、他の機能は通常どおり動作する。
func NewRouter(cfg *config.Config, db *gorm.DB, authClient *firebaseauth.Client, geminiClient *ai.GeminiClient) *gin.Engine {
	gin.SetMode(cfg.GinMode)
	engine := gin.New()
	engine.Use(gin.Logger())
	engine.MaxMultipartMemory = 8 << 20
	// Cloud Runは、HTTP/1.1のリクエスト本文を32MiBまでしか通さない。50MBまでの動画を受け取るには、
	// HTTP/2(h2c)で受け付ける必要がある(デプロイ時に --use-http2 を付ける。HTTP/1.1のリクエストも引き続き受け付ける)。
	engine.UseH2C = true

	// ---- グローバルミドルウェア ----
	engine.Use(middleware.SecurityHeadersMiddleware())
	engine.Use(middleware.CORSMiddleware(cfg.AllowOrigins))
	// Recoveryは、CORSの後ろに置く。内部エラー(panic)の500にもCORSヘッダーが付き、ブラウザが「CORSエラー」ではなく
	// 本来のエラーとして受け取れる(原因の切り分けがしやすい)。
	engine.Use(gin.Recovery())
	engine.Use(middleware.OverloadMiddleware(cfg.MaxConcurrentRequests))

	// メンテナンスモード(管理画面のAPIなど一部を除き、一般の利用者のAPIを止める。既定はON)
	settingsDAO := dao.NewSettingsDAO(db)
	maintenance := usecase.NewMaintenanceService(settingsDAO, cfg.MaintenanceDefaultOn)
	engine.Use(middleware.MaintenanceMiddleware(func() (bool, string) {
		st := maintenance.State()
		return st.Enabled, st.Message
	}))

	// 監査ログと異常検知(記録は非同期。DBが遅くてもリクエストは待たされない)
	auditLogger := audit.NewLogger(dao.NewAuditDAO(db))
	auditLogger.Start(time.Duration(cfg.AuditRetentionDays) * 24 * time.Hour)
	detector := audit.NewDetector()
	engine.Use(middleware.AuditMiddleware(auditLogger, detector))
	engine.Use(middleware.BodyLimitMiddleware(8<<20, map[string]int64{
		// 商品動画(50MB以下)を受け取るルートだけ上限を引き上げる(マルチパートの区切り分の余裕を足す)
		"/api/ai/shorten-video": usecase.MaxVideoRequestBytes,
	}))

	// ---- DAO層 ----
	userDAO := dao.NewUserDAO(db)
	productDAO := dao.NewProductDAO(db)
	purchaseDAO := dao.NewPurchaseDAO(db)
	messageDAO := dao.NewMessageDAO(db)
	likeDAO := dao.NewLikeDAO(db)
	priceDAO := dao.NewPriceDAO(db)
	videoDAO := dao.NewVideoDAO(db)
	rankingDAO := dao.NewRankingDAO(db)
	aiUsageDAO := dao.NewAIUsageDAO(db)
	adminDAO := dao.NewAdminDAO(db)
	adminUserDAO := dao.NewAdminUserDAO(db)
	adminActivityDAO := dao.NewAdminActivityDAO(db)
	noticeDAO := dao.NewNoticeDAO(db)
	outboxDAO := dao.NewOutboxDAO(db)

	// ユーザーごとの1日のAI利用上限(トークン)。AIの呼び出しは、このメーターで数えられ、上限に達すると止まる。
	aiMeter := usecase.NewAIUsageMeter(aiUsageDAO, cfg.AIDailyTokenLimit)
	if geminiClient != nil {
		geminiClient.SetMeter(aiMeter)
	}
	log.Printf("[ai-quota] daily limit per user: %d tokens (max per listing: %d x %d)",
		aiMeter.Limit(), usecase.MaxAITokensPerListing(), usecase.AIListingMultiplier)

	// ---- Usecase層 ----
	aiUsecase := usecase.NewAIUsecase(geminiClient, usecase.WithModerationFailOpen(cfg.ModerationFailOpen))
	userUsecase := usecase.NewUserUsecase(userDAO)
	productUsecase := usecase.NewProductUsecase(productDAO, likeDAO, aiUsecase, usecase.WithVideoDAO(videoDAO))
	purchaseUsecase := usecase.NewPurchaseUsecase(db, productDAO, purchaseDAO)
	messageUsecase := usecase.NewMessageUsecase(messageDAO, userDAO, productDAO)
	accountUsecase := usecase.NewAccountUsecase(userDAO, productDAO)
	activityUsecase := usecase.NewActivityUsecase(userDAO, messageDAO, purchaseDAO)

	// 価格分布: 公式APIのあるサイト(楽天市場・Yahoo!ショッピング)のみ。認証情報が未設定のサイトは使わない。
	priceService := &pricing.Service{
		Sources: []pricing.Source{
			&pricing.Rakuten{
				ApplicationID: cfg.RakutenApplicationID, AccessKey: cfg.RakutenAccessKey,
				Referer: cfg.RakutenReferer, Endpoint: cfg.RakutenEndpoint,
				PageInterval: 1100 * time.Millisecond,
			},
			&pricing.YahooShopping{AppID: cfg.YahooAppID, PageInterval: 1100 * time.Millisecond},
		},
		Matcher: &pricing.Matcher{Gen: usecase.NewPricingGenerator(geminiClient), Fetcher: pricing.NewImageFetcher()},
		Bins:    10,
	}
	priceUsecase := usecase.NewPriceUsecase(priceService, productDAO, priceDAO, aiUsecase, cfg.PriceCacheTTL)

	// 商品動画の短縮に使うffmpegが無い環境でも、サーバーは起動する(動画機能だけ 503 VIDEO_UNAVAILABLE になる)
	videoProcessor, err := video.NewProcessor(cfg.FFmpegPath, cfg.FFprobePath, cfg.MaxConcurrentVideoJobs)
	if err != nil {
		// 動画の短縮が「利用できません」になる最もよくある原因は、デプロイしたイメージにffmpegが入っていないこと
		log.Printf("[video] video shortening is DISABLED (ffmpeg/ffprobe not found; check the Dockerfile and FFMPEG_PATH): %v", err)
		videoProcessor = nil
	} else {
		ff, fp := videoProcessor.Path()
		log.Printf("[video] video shortening is enabled (ffmpeg=%s ffprobe=%s)", ff, fp)
	}
	videoUsecase := usecase.NewVideoUsecase(videoProcessor, videoDAO, aiUsecase)

	// 管理画面・お知らせ・メール(送信はDBの送信キュー経由で、バックグラウンドで行う)
	mailCfg := mailer.Config{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername,
		Password: cfg.SMTPPassword, From: cfg.MailFrom, FromName: cfg.MailFromName}
	mailEnabled := mailCfg.Enabled()
	if mailEnabled {
		mailer.NewWorker(outboxDAO, mailer.New(mailCfg)).Start()
		log.Printf("[mail] enabled (host=%s from=%s)", cfg.SMTPHost, cfg.MailFrom)
	} else {
		log.Printf("[mail] DISABLED (set SMTP_HOST and MAIL_FROM to send notices / anomaly alerts by email)")
	}
	adminUsecase := usecase.NewAdminUsecase(adminDAO, adminUserDAO, adminActivityDAO, outboxDAO,
		usecase.NewFirebaseIdentity(authClient), mailEnabled)
	// 管理画面のメールコード認証(多要素認証)。コードの送信にメールが必須(メール未設定だと管理画面にログインできない)
	adminAuthUsecase := usecase.NewAdminAuthUsecase(usecase.AdminAuthConfig{
		CodeTTL: cfg.AdminMFACodeTTL, SessionTTL: cfg.AdminSessionTTL, SessionIdle: cfg.AdminSessionIdle,
		ResendCooldown: 60 * time.Second, MaxCodesPerHr: 5, MaxAttempts: 5,
	}, dao.NewAdminAuthDAO(db), userDAO, outboxDAO, usecase.NewFirebaseIdentity(authClient), mailEnabled)
	adminAuthUsecase.Start()
	adminUsecase.WithSessionRevoker(adminAuthUsecase)
	reauthWindow := cfg.AdminReauthWindow
	noticeUsecase := usecase.NewNoticeUsecase(noticeDAO, userDAO, adminUserDAO, outboxDAO, mailEnabled, cfg.FrontendURL)
	if mailEnabled {
		notifier := usecase.NewAnomalyNotifier(adminDAO, outboxDAO, cfg.FrontendURL)
		auditLogger.SetOnAnomaly(notifier.Observe)
		notifier.Start()
	}

	// ---- Controller層 ----
	userController := controller.NewUserController(userUsecase, cfg.SessionInactivityTimeout).WithRoleLookup(adminUsecase.RoleOf)
	productController := controller.NewProductController(productUsecase)
	purchaseController := controller.NewPurchaseController(purchaseUsecase)
	messageController := controller.NewMessageController(messageUsecase)
	accountController := controller.NewAccountController(accountUsecase)
	activityController := controller.NewActivityController(activityUsecase).WithNotices(noticeUsecase)
	noticeController := controller.NewNoticeController(noticeUsecase)
	adminAuthController := controller.NewAdminAuthController(adminAuthUsecase, int(reauthWindow/time.Minute))
	adminController := controller.NewAdminController(adminUsecase, noticeUsecase, maintenance)

	// 多言語対応(Phase 15)。DEEPL_API_KEY が未設定なら翻訳は無効(日本語だけで動き、非表示語の変換は行う)。
	// (型つきのnilがインターフェースに入らないよう、設定されたときだけ代入する)
	var trBackend translate.Backend
	var trGlossary translate.GlossaryAPI
	if cfg.DeepLAPIKey != "" {
		deepl := translate.NewClient(cfg.DeepLAPIKey, cfg.DeepLAPIURL)
		trBackend, trGlossary = deepl, deepl
		log.Printf("[translate] DeepL enabled (style rules: %v)", cfg.DeepLStyleRules)
	} else {
		log.Println("[translate] DEEPL_API_KEY is empty; translation is disabled")
	}
	translationService := usecase.NewTranslationService(dao.NewTranslationDAO(db), settingsDAO, trBackend, trGlossary,
		usecase.TranslationOptions{
			StyleRules: cfg.DeepLStyleRules, UserLimit: cfg.TranslateUserDailyChars,
			AnonLimit: cfg.TranslateAnonDailyChars, GlobalLimit: cfg.TranslateGlobalDailyChars,
		})
	if err := translationService.Load(); err != nil {
		// 読み込めない間は、非表示語・翻訳しない語が効かない。気づけるよう、目立つログを残す
		log.Printf("[translate][warn] failed to load translation rules (hidden words are NOT applied until it succeeds): %v", err)
	}
	translationService.StartRefresher(context.Background())
	translationController := controller.NewTranslationController(translationService)
	adminTranslationController := controller.NewAdminTranslationController(translationService)
	aiController := controller.NewAIController(aiUsecase, productUsecase)
	priceController := controller.NewPriceController(priceUsecase)
	rankingController := controller.NewRankingController(usecase.WithAdminRole(usecase.NewRankingUsecase(rankingDAO, productDAO), adminUsecase.RoleOf))
	videoController := controller.NewVideoController(videoUsecase)

	firebaseOnly := middleware.FirebaseAuthMiddleware(authClient)
	authMW := middleware.AuthMiddleware(authClient, userDAO, cfg.SessionInactivityTimeout)

	// ---- ヘルスチェック(Cloud Run用) ----
	engine.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := engine.Group("/api")
	{
		// ---- 公開ルート ----
		// メンテナンス中かどうか(フロントエンドの画面切り替え用。未ログインでも確認できる)
		api.GET("/maintenance", middleware.RateLimitPerIP(240, time.Minute), adminController.PublicMaintenance)
		// 言語の切り替え・画面の翻訳(未ログインでも使える。ログイン済みならユーザーごと、未ログインならIPごとに文字数を制限する)
		api.GET("/i18n/config", middleware.RateLimitPerIP(120, time.Minute), translationController.Config)
		api.POST("/i18n/translate",
			middleware.OptionalAuthMiddleware(authClient, userDAO),
			middleware.RateLimitPerIP(300, time.Minute), middleware.RateLimitPerUser(300, time.Minute),
			translationController.Translate)
		api.GET("/profiles/:id", userController.GetPublicProfile)
		api.GET("/profiles/:id/avatar", userController.GetAvatar)
		api.GET("/profiles/:id/products", productController.ListSellerProducts)
		// 商品の短縮動画。商品詳細ページだけが読み込む(一覧には含めない)
		api.GET("/products/:id/video", videoController.GetProductVideo)
		api.GET("/products", productController.ListProducts)
		// 人気ランキング(未ログインでも閲覧できる)。IPごとに粗い回数制限をかける
		api.GET("/rankings", middleware.RateLimitPerIP(120, time.Minute), rankingController.GetRankings)
		api.GET("/products/:id", productController.GetProduct)
		api.GET("/products/:id/image", productController.GetProductImage)

		// ---- Firebaseトークンのみ検証するルート(アプリDB未登録でも呼べる) ----
		// 新規登録・ログイン直後の確認・セッション復元は、未登録ユーザーでも到達できる必要がある。
		fb := api.Group("")
		fb.Use(firebaseOnly)
		{
			fb.POST("/users/register", userController.Register)
			fb.POST("/users/login", userController.Login)
			fb.GET("/users/me", userController.GetMe)
			fb.POST("/users/restore", accountController.Restore)
		}

		// ---- 登録済みユーザー必須ルート ----
		authed := api.Group("")
		authed.Use(authMW)
		// 認証後の共通: AI利用量を数えるための利用者ID、ユーザーごとの回数制限(読み取りも含めて1分240回、変更系は別に1分60回)
		authed.Use(middleware.AIContext(), middleware.RateLimitPerUser(240, time.Minute), middleware.RateLimitWritesPerUser(60, time.Minute))
		{
			authed.PUT("/users/me", userController.UpdateMe)
			authed.DELETE("/users/me", accountController.DeleteMe)
			authed.PUT("/users/me/avatar", middleware.UploadGuard(detector), userController.UploadAvatar)
			authed.DELETE("/users/me/avatar", userController.DeleteAvatar)
			authed.POST("/users/heartbeat", userController.Heartbeat)

			authed.GET("/me/notifications", activityController.GetNotifications)
			authed.GET("/me/notices", noticeController.ListMine)
			authed.POST("/me/notices/read", noticeController.MarkAllRead)
			authed.POST("/me/notices/:id/read", noticeController.MarkRead)
			authed.GET("/me/sales", activityController.ListMySales)
			authed.POST("/me/sales/seen", activityController.MarkSalesSeen)

			// 管理者(管理運用者・管理閲覧者)は、出品・購入・いいねができない(forbidAdmin。権限は毎回DBで確認する)
			forbidAdmin := middleware.ForbidAdminAccounts(adminUsecase.RoleOf)
			authed.POST("/products", forbidAdmin, middleware.UploadGuard(detector), productController.CreateProduct)
			// 商品ページを開いたことの記録(アクセス数ランキング用)。出品者本人などは数えられない
			authed.POST("/products/:id/view", rankingController.RecordView)
			authed.PUT("/products/:id", productController.UpdateProduct)
			authed.DELETE("/products/:id", productController.DeleteProduct)
			authed.POST("/products/:id/like", forbidAdmin, productController.LikeProduct)
			authed.DELETE("/products/:id/like", productController.UnlikeProduct)
			authed.GET("/likes/me", productController.ListMyLikes)
			authed.GET("/me/products", productController.ListMyProducts)
			authed.GET("/me/liked-products", productController.ListMyLikedProducts)

			authed.POST("/products/:id/purchase", forbidAdmin, purchaseController.PurchaseProduct)
			authed.GET("/purchases/me", purchaseController.ListMyPurchases)

			authed.POST("/messages", messageController.SendMessage)
			authed.GET("/messages/conversations", messageController.ListConversations)
			authed.GET("/messages/conversations/:userId", messageController.GetConversation)

			// AI・外部APIを使うルートは、ユーザーごとに回数を制限する(費用・外部の利用枠の保護)
			authed.POST("/ai/generate-description", middleware.RateLimitPerUser(30, time.Minute), middleware.AIQuota(aiMeter), aiController.GenerateDescription)
			authed.POST("/ai/ask", middleware.RateLimitPerUser(30, time.Minute), middleware.AIQuota(aiMeter), aiController.AskQuestion)
			authed.POST("/ai/analyze-image", middleware.RateLimitPerUser(30, time.Minute), middleware.UploadGuard(detector), middleware.AIQuota(aiMeter), aiController.AnalyzeImage)
			authed.POST("/ai/check-title", middleware.RateLimitPerUser(60, time.Minute), middleware.AIQuota(aiMeter), aiController.CheckTitle)

			// 動画の短縮: 1回に時間とAI費用がかかるため、回数を厳しく制限する(フォーム単位の3回上限は別途サーバー側で数える)
			authed.POST("/ai/shorten-video", middleware.RateLimitPerUser(6, 10*time.Minute), middleware.UploadGuard(detector), middleware.AIQuota(aiMeter), videoController.ShortenVideo)
			authed.GET("/videos/drafts/:id", videoController.GetDraftClip)

			authed.POST("/price/analyze", middleware.RateLimitPerUser(5, 10*time.Minute), middleware.UploadGuard(detector), middleware.AIQuota(aiMeter), priceController.AnalyzeListing)
			authed.GET("/products/:id/price-distribution", middleware.RateLimitPerUser(20, 10*time.Minute), priceController.GetProductDistribution)
		}
	}

	// ---- 管理画面のAPI ----
	// 守り方(上から順に、すべて満たさないと通らない):
	//  1) Firebaseのパスワードログイン(authMW)  2) 管理者権限(リクエストのたびにDBで確認)
	//  3) 登録メールアドレスに届いたコードの確認済みセッション(多要素認証)
	//  4) 変更を伴う操作は管理運用者だけ + 直前にパスワードで再ログインしていること
	// 管理画面の操作は、閲覧も含めてすべて操作ログに残る。メンテナンス中でも使える。
	admin := api.Group("/admin")
	admin.Use(authMW, middleware.AdminRequired(adminUsecase.RoleOf), middleware.RateLimitPerUser(300, time.Minute))
	{
		// メール認証の前でも呼べるもの
		admin.GET("/me", adminAuthController.Me)
		admin.POST("/mfa/send", adminAuthController.SendCode)
		admin.POST("/mfa/verify", adminAuthController.VerifyCode)

		secured := admin.Group("")
		secured.Use(middleware.AdminSessionRequired(adminAuthUsecase.CheckSession))
		{
			secured.POST("/mfa/logout", adminAuthController.Logout)
			secured.GET("/users", adminController.ListUsers)
			secured.GET("/users/:id", adminController.GetUser)
			secured.GET("/users/:id/activities", adminController.ListUserActivities)
			secured.GET("/logs", adminController.ListLogs)
			secured.GET("/admins", adminController.ListAdmins)
			secured.GET("/maintenance", adminController.GetMaintenance)
			secured.GET("/notices", adminController.ListNotices)
			secured.GET("/translation", adminTranslationController.Get)

			op := secured.Group("")
			op.Use(middleware.OperatorRequired(), middleware.RecentLoginRequired(reauthWindow, adminAuthUsecase.ConsumeReauth))
			{
				op.PATCH("/users/:id", adminController.UpdateUser)
				op.POST("/users/:id/messages/:mid/reveal", adminController.RevealMessage)
				op.PUT("/admins", adminController.ChangeRoles)
				op.PUT("/maintenance", adminController.SetMaintenance)
				op.POST("/notices", adminController.SendNotice)
				op.PUT("/translation/rules", adminTranslationController.ReplaceRules)
				op.PUT("/translation/pages", adminTranslationController.ReplacePages)
				op.POST("/translation/manual", adminTranslationController.UpsertManual)
				op.DELETE("/translation/manual/:id", adminTranslationController.DeleteManual)
				op.POST("/translation/sync", adminTranslationController.Resync)
			}
		}
	}

	return engine
}
