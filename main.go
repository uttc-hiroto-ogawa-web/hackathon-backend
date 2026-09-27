// Command server はフリマアプリのバックエンドAPIサーバーのエントリーポイント。
// レイヤードアーキテクチャ: controller -> usecase -> dao -> model の順に依存する。
package main

import (
	"context"
	"log"

	"flea-market-app/backend/config"
	"flea-market-app/backend/model"
	"flea-market-app/backend/router"

	firebase "firebase.google.com/go/v4"
	firebaseauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func main() {
	cfg := config.Load()

	db := connectDatabase(cfg)
	if err := autoMigrate(db); err != nil {
		log.Fatalf("failed to auto-migrate database: %v", err)
	}

	authClient := initFirebaseAuth(cfg)

	engine := router.NewRouter(cfg, db, authClient)

	log.Printf("starting server on port %s (mode=%s)", cfg.Port, cfg.GinMode)
	if err := engine.Run("0.0.0.0:" + cfg.Port); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func connectDatabase(cfg *config.Config) *gorm.DB {
	db, err := gorm.Open(postgres.Open(cfg.DSN()), &gorm.Config{})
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
