// Command server はフリマアプリのバックエンドAPIサーバーのエントリーポイント。
// レイヤードアーキテクチャ: controller -> usecase -> dao -> model の順に依存する。
package main


import (
	"context"
	"log"
	_ "embed"
	"strings"

	"hackathon-backend/ai"
	"hackathon-backend/model"
	"hackathon-backend/config"
	"hackathon-backend/router"

	firebase "firebase.google.com/go/v4"
	firebaseauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

//go:embed dao/init.sql
var initSQL string

func main() {
	cfg := config.Load()

	db := connectDatabase(cfg)
	if err := runInitSQL(db); err != nil {
        log.Fatalf("failed to initialize database from init.sql: %v", err)
    }

	
	authClient := initFirebaseAuth(cfg)
	geminiClient := initGeminiClient(cfg)

	engine := router.NewRouter(cfg, db, authClient, geminiClient)

	log.Printf("starting server on port %s (mode=%s)", cfg.Port, cfg.GinMode)
	if err := engine.Run("0.0.0.0:" + cfg.Port); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func connectDatabase(cfg *config.Config) *gorm.DB {
	db, err := gorm.Open(mysql.Open(cfg.DSN()), &gorm.Config{})
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	return db
}

// autoMigrate はGORMのAutoMigrateでスキーマを最新化する。
// 本番運用ではdao/init.sqlをベースにしたマイグレーションツールとの併用を推奨するが、
// ハッカソン用途としてはAutoMigrateで開発速度を優先する。
func autoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.User{},
		&model.Product{},
		&model.Purchase{},
		&model.Message{},
		&model.Like{},
	)
}

func initFirebaseAuth(cfg *config.Config) *firebaseauth.Client {
	ctx := context.Background()

	var app *firebase.App
	var err error

	if cfg.FirebaseCredentialsPath != "" {
		opt := option.WithCredentialsFile(cfg.FirebaseCredentialsPath)
		app, err = firebase.NewApp(ctx, &firebase.Config{ProjectID: cfg.FirebaseProjectID}, opt)
	} else {
		// GOOGLE_APPLICATION_CREDENTIALS環境変数やCloud Runのデフォルト認証情報を利用する。
		app, err = firebase.NewApp(ctx, &firebase.Config{ProjectID: cfg.FirebaseProjectID})
	}
	if err != nil {
		log.Fatalf("failed to initialize firebase app: %v", err)
	}

	authClient, err := app.Auth(ctx)
	if err != nil {
		log.Fatalf("failed to initialize firebase auth client: %v", err)
	}
	return authClient
}

// initGeminiClient はGemini Enterprise Agent Platform(Vertex AI)向けのクライアントを
// ADC(Application Default Credentials)で初期化する。
// ADCの解決は起動時に一度だけ行い、失敗した場合は起動自体を止める(フェイルファスト)。
func initGeminiClient(cfg *config.Config) *ai.GeminiClient {
	ctx := context.Background()

	client, err := ai.NewGeminiClient(ctx, cfg.GeminiProjectID, cfg.GeminiLocation, cfg.GeminiModel)
	if err != nil {
		log.Fatalf("failed to initialize gemini client (ADC): %v", err)
	}
	return client
}


// runInitSQL は init.sql の各 SQL 文を順番に実行する。
func runInitSQL(db *gorm.DB) error {
    statements := strings.Split(initSQL, ";")

    for _, statement := range statements {
        statement = strings.TrimSpace(statement)
        if statement == "" {
            continue
        }

        if err := db.Exec(statement).Error; err != nil {
            return err
        }
    }

    log.Println("database initialized successfully from init.sql")
    return nil
}