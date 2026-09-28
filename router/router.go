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
// geminiClient はADC認証込みで起動時(main.go)に初期化済みのものを受け取る。
func NewRouter(cfg *config.Config, db *gorm.DB, authClient *firebaseauth.Client, geminiClient *ai.GeminiClient) *gin.Engine {
	//DB初期化
	if err := dao.RunInitSQL(db); err != nil {
		return nil, err
	}

	r := gin.Default()

	//router
	gin.SetMode(cfg.GinMode)
	engine := gin.New()
	engine.Use(gin.Logger(), gin.Recovery())
	

	// ---- グローバルミドルウェア ----
	engine.Use(middleware.SecurityHeadersMiddleware())
	engine.Use(middleware.CORSMiddleware(cfg.AllowedOrigins))
	engine.Use(middleware.CSRFMiddleware(cfg.CSRFSecret))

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
	messageUsecase := usecase.NewMessageUsecase(messageDAO, userDAO)

	// ---- Controller層 ----
	userController := controller.NewUserController(userUsecase, authClient)
	productController := controller.NewProductController(productUsecase)
	purchaseController := controller.NewPurchaseController(purchaseUsecase)
	messageController := controller.NewMessageController(messageUsecase)
	aiController := controller.NewAIController(aiUsecase, productUsecase)

	authMW := middleware.AuthMiddleware(authClient, userDAO, cfg.SessionInactivityTimeout)

	// ---- ヘルスチェック(Cloud Run用) ----
	engine.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := engine.Group("/api")
	{
		// 認証(ユーザー登録・プロビジョニング): Firebaseトークンの検証のみで、
		// アプリDBへの登録がまだ済んでいなくても呼び出せる必要があるため、authMWの外に置く。
		api.POST("/users/sync", userController.SyncUser)

		// 商品閲覧は未ログインでも可能(フリマアプリとして商品一覧・詳細は公開)。
		api.GET("/products", productController.ListProducts)
		api.GET("/products/:id", productController.GetProduct)

		// ---- 認証必須ルート ----
		authed := api.Group("")
		authed.Use(authMW)
		{
			authed.GET("/users/me", userController.GetMe)
			authed.PUT("/users/me", userController.UpdateMe)

			authed.POST("/products", productController.CreateProduct)
			authed.PUT("/products/:id", productController.UpdateProduct)
			authed.DELETE("/products/:id", productController.DeleteProduct)
			authed.POST("/products/:id/like", productController.LikeProduct)
			authed.DELETE("/products/:id/like", productController.UnlikeProduct)
			authed.GET("/likes/me", productController.ListMyLikes)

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

	return r,nil,engine
}
