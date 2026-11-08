package router

import (
	"net/http"

	"hackathon-backend/ai"
	"hackathon-backend/config"
	"hackathon-backend/controller"
	"hackathon-backend/dao"
	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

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
	engine.Use(middleware.BodyLimitMiddleware(8 << 20))

	// ---- DAO層 ----
	userDAO := dao.NewUserDAO(db)
	productDAO := dao.NewProductDAO(db)
	purchaseDAO := dao.NewPurchaseDAO(db)
	messageDAO := dao.NewMessageDAO(db)
	likeDAO := dao.NewLikeDAO(db)

	// ---- Usecase層 ----
	aiUsecase := usecase.NewAIUsecase(geminiClient)
	userUsecase := usecase.NewUserUsecase(userDAO)
	productUsecase := usecase.NewProductUsecase(productDAO, likeDAO, aiUsecase)
	purchaseUsecase := usecase.NewPurchaseUsecase(db, productDAO, purchaseDAO)
	messageUsecase := usecase.NewMessageUsecase(messageDAO, userDAO, productDAO)
	accountUsecase := usecase.NewAccountUsecase(userDAO, productDAO)
	activityUsecase := usecase.NewActivityUsecase(userDAO, messageDAO, purchaseDAO)

	// ---- Controller層 ----
	userController := controller.NewUserController(userUsecase, cfg.SessionInactivityTimeout)
	productController := controller.NewProductController(productUsecase)
	purchaseController := controller.NewPurchaseController(purchaseUsecase)
	messageController := controller.NewMessageController(messageUsecase)
	accountController := controller.NewAccountController(accountUsecase)
	activityController := controller.NewActivityController(activityUsecase)
	aiController := controller.NewAIController(aiUsecase, productUsecase)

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

			authed.POST("/ai/generate-description", aiController.GenerateDescription)
			authed.POST("/ai/ask", aiController.AskQuestion)
			authed.POST("/ai/analyze-image", aiController.AnalyzeImage)
		}
	}

	return engine
}
