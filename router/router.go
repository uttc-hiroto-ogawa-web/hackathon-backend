package router

import (
	"log"
	"net/http"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/config"
	"hackathon-backend/controller"
	"hackathon-backend/dao"
	"hackathon-backend/middleware"
	"hackathon-backend/pricing"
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
	engine.Use(gin.Logger(), gin.Recovery())
	engine.MaxMultipartMemory = 8 << 20

	// ---- グローバルミドルウェア ----
	engine.Use(middleware.SecurityHeadersMiddleware())
	engine.Use(middleware.CORSMiddleware(cfg.AllowOrigins))
	engine.Use(middleware.OverloadMiddleware(cfg.MaxConcurrentRequests))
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
		log.Printf("[video] video shortening is disabled: %v", err)
		videoProcessor = nil
	}
	videoUsecase := usecase.NewVideoUsecase(videoProcessor, videoDAO, aiUsecase)

	// ---- Controller層 ----
	userController := controller.NewUserController(userUsecase, cfg.SessionInactivityTimeout)
	productController := controller.NewProductController(productUsecase)
	purchaseController := controller.NewPurchaseController(purchaseUsecase)
	messageController := controller.NewMessageController(messageUsecase)
	accountController := controller.NewAccountController(accountUsecase)
	activityController := controller.NewActivityController(activityUsecase)
	aiController := controller.NewAIController(aiUsecase, productUsecase)
	priceController := controller.NewPriceController(priceUsecase)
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
		api.GET("/profiles/:id", userController.GetPublicProfile)
		api.GET("/profiles/:id/avatar", userController.GetAvatar)
		api.GET("/profiles/:id/products", productController.ListSellerProducts)
		// 商品の短縮動画。商品詳細ページだけが読み込む(一覧には含めない)
		api.GET("/products/:id/video", videoController.GetProductVideo)
		api.GET("/products", productController.ListProducts)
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
		{
			authed.PUT("/users/me", userController.UpdateMe)
			authed.DELETE("/users/me", accountController.DeleteMe)
			authed.PUT("/users/me/avatar", userController.UploadAvatar)
			authed.DELETE("/users/me/avatar", userController.DeleteAvatar)
			authed.POST("/users/heartbeat", userController.Heartbeat)

			authed.GET("/me/notifications", activityController.GetNotifications)
			authed.GET("/me/sales", activityController.ListMySales)
			authed.POST("/me/sales/seen", activityController.MarkSalesSeen)

			authed.POST("/products", productController.CreateProduct)
			authed.PUT("/products/:id", productController.UpdateProduct)
			authed.DELETE("/products/:id", productController.DeleteProduct)
			authed.POST("/products/:id/like", productController.LikeProduct)
			authed.DELETE("/products/:id/like", productController.UnlikeProduct)
			authed.GET("/likes/me", productController.ListMyLikes)
			authed.GET("/me/products", productController.ListMyProducts)
			authed.GET("/me/liked-products", productController.ListMyLikedProducts)

			authed.POST("/products/:id/purchase", purchaseController.PurchaseProduct)
			authed.GET("/purchases/me", purchaseController.ListMyPurchases)

			authed.POST("/messages", messageController.SendMessage)
			authed.GET("/messages/conversations", messageController.ListConversations)
			authed.GET("/messages/conversations/:userId", messageController.GetConversation)

			// AI・外部APIを使うルートは、ユーザーごとに回数を制限する(費用・外部の利用枠の保護)
			authed.POST("/ai/generate-description", middleware.RateLimitPerUser(30, time.Minute), aiController.GenerateDescription)
			authed.POST("/ai/ask", middleware.RateLimitPerUser(30, time.Minute), aiController.AskQuestion)
			authed.POST("/ai/analyze-image", middleware.RateLimitPerUser(30, time.Minute), aiController.AnalyzeImage)
			authed.POST("/ai/check-title", middleware.RateLimitPerUser(60, time.Minute), aiController.CheckTitle)

			// 動画の短縮: 1回に時間とAI費用がかかるため、回数を厳しく制限する(フォーム単位の3回上限は別途サーバー側で数える)
			authed.POST("/ai/shorten-video", middleware.RateLimitPerUser(6, 10*time.Minute), videoController.ShortenVideo)
			authed.GET("/videos/drafts/:id", videoController.GetDraftClip)

			authed.POST("/price/analyze", middleware.RateLimitPerUser(5, 10*time.Minute), priceController.AnalyzeListing)
			authed.GET("/products/:id/price-distribution", middleware.RateLimitPerUser(20, 10*time.Minute), priceController.GetProductDistribution)
		}
	}

	return engine
}
