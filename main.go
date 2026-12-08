// Command server はフリマアプリのバックエンドAPIサーバーのエントリーポイント。
// レイヤードアーキテクチャ: controller -> usecase -> dao -> model の順に依存する。
package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/config"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/router"
	"hackathon-backend/secure"

	firebase "firebase.google.com/go/v4"
	firebaseauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

//go:embed dao/init.sql
var initSQL string

var dbNameRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func main() {
	cfg := config.Load()

	// 個人情報の暗号化鍵。無い・不正なときは、平文で保存してしまわないよう起動しない。
	if err := secure.Init(cfg.DataEncryptionKey, cfg.DataHashKey); err != nil {
		log.Fatalf("invalid data protection keys (DATA_ENCRYPTION_KEY / DATA_HASH_KEY): %v", err)
	}

	// 1) DB(スキーマ)が無ければ作成 → 2) 接続 → 3) テーブル作成 → 4) 既存テーブルへの列追加
	ensureDatabase(cfg)
	db := connectDatabase(cfg)
	if err := runInitSQL(db); err != nil {
		log.Fatalf("failed to initialize database from init.sql: %v", err)
	}
	if err := migrateSchema(db); err != nil {
		log.Fatalf("failed to migrate schema: %v", err)
	}
	// 既存の個人情報(氏名・住所・メール・ユーザー名・年齢・配送先)を暗号化したものに置き換える(移行済みなら何もしない)
	if err := dao.MigratePersonalData(db); err != nil {
		log.Fatalf("failed to protect personal data: %v", err)
	}

	// 管理運用者が1人もいないときだけ、指定のメールアドレスのユーザーを管理運用者にする(初期設定用)
	if len(cfg.AdminBootstrapEmails) > 0 {
		n, err := dao.NewAdminDAO(db).BootstrapOperators(cfg.AdminBootstrapEmails)
		if err != nil {
			log.Printf("[admin] bootstrap failed: %v", err)
		} else if n > 0 {
			log.Printf("[admin] bootstrapped %d operator(s)", n)
		}
	}

	// 管理者(管理運用者・管理閲覧者)は出品できない。この制限の前から管理者だったアカウントの、未売却の出品を取り消す
	if cfg.AdminCancelListingsOnStart {
		if n, err := dao.NewAdminDAO(db).CancelListingsOfAdmins(); err != nil {
			log.Printf("[admin] failed to cancel listings of administrators: %v", err)
		} else if n > 0 {
			log.Printf("[admin] cancelled %d listing(s) of administrator accounts", n)
		}
	}

	authClient := initFirebaseAuth(cfg)
	geminiClient := initGeminiClient(cfg)

	engine := router.NewRouter(cfg, db, authClient, geminiClient)

	log.Printf("starting server on port %s (mode=%s)", cfg.Port, cfg.GinMode)
	if err := engine.Run("0.0.0.0:" + cfg.Port); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

// openWithRetry はCloud SQLのソケット/ネットワークが起動直後で未準備の場合に備え、数回リトライする。
func openWithRetry(dsn string) (*gorm.DB, error) {
	var lastErr error
	for attempt := 1; attempt <= 5; attempt++ {
		db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
			Logger: logger.Default.LogMode(logger.Warn),
		})
		if err == nil {
			return db, nil
		}
		lastErr = err
		log.Printf("[db] connect attempt %d/5 failed: %v", attempt, err)
		time.Sleep(time.Duration(attempt) * 2 * time.Second)
	}
	return nil, lastErr
}

// ensureDatabase はDB(スキーマ)が存在しなければ作成する。
// 「DBが作成されていない」状態(Cloud SQLインスタンスだけ作って DB_NAME のDBが無い)でも起動できるようにする。
// 権限が無い場合は警告のみで続行する(既にDBがあるなら後続の接続は成功する)。
func ensureDatabase(cfg *config.Config) {
	if !dbNameRe.MatchString(cfg.DBName) {
		log.Fatalf("invalid DB_NAME %q (allowed: letters, digits, underscore)", cfg.DBName)
	}

	db, err := openWithRetry(cfg.DSN(false))
	if err != nil {
		log.Printf("[db] could not connect without database name, skipping CREATE DATABASE: %v", err)
		return
	}
	defer func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}()

	stmt := fmt.Sprintf("CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4", cfg.DBName)
	if err := db.Exec(stmt).Error; err != nil {
		log.Printf("[db] CREATE DATABASE failed (continuing, the database may already exist): %v", err)
		return
	}
	log.Printf("[db] database %q is ready", cfg.DBName)
}

func connectDatabase(cfg *config.Config) *gorm.DB {
	db, err := openWithRetry(cfg.DSN(true))
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	return db
}

// runInitSQL は init.sql の各 SQL 文を順番に実行する(すべて IF NOT EXISTS のため何度実行しても安全)。
// 「--」で始まるコメント行を取り除いてからセミコロンで分割する。
func runInitSQL(db *gorm.DB) error {
	var sb strings.Builder
	for _, line := range strings.Split(initSQL, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		sb.WriteString(line)
		sb.WriteString("\n")
	}

	for _, statement := range strings.Split(sb.String(), ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if err := db.Exec(statement).Error; err != nil {
			return fmt.Errorf("%w (statement: %.80s...)", err, statement)
		}
	}

	log.Println("database initialized successfully from init.sql")
	return nil
}

// migrateSchema は「CREATE TABLE IF NOT EXISTS では追加されない」既存テーブルへの新規列を補う。
// 旧バージョンのusersテーブル(name/emailのみ)が既にあるDBでも、起動時に新しい列が追加される。
func migrateSchema(db *gorm.DB) error {
	migrator := db.Migrator()
	columns := []struct {
		model interface{}
		field string
	}{
		{&model.User{}, "Username"},
		{&model.User{}, "Furigana"},
		{&model.User{}, "Age"},
		{&model.User{}, "Address"},
		// 個人情報の暗号化(検索用のハッシュ列)
		{&model.User{}, "EmailHash"},
		{&model.User{}, "UsernameHash"},
		{&model.User{}, "SalesSeenAt"},
		{&model.User{}, "DeletedAt"},
		{&model.Product{}, "HasVideo"},
		// 管理画面(Phase 13)
		{&model.User{}, "Status"},
		{&model.User{}, "DeletedByAdmin"},
		{&model.AuditLog{}, "Category"},
		{&model.AuditLog{}, "Summary"},
		// 重要な操作の再ログインを1回ごとにする(Phase 16)
		{&model.AdminSession{}, "ReauthAuthTime"},
	}
	for _, col := range columns {
		if migrator.HasColumn(col.model, col.field) {
			continue
		}
		if err := migrator.AddColumn(col.model, col.field); err != nil {
			return fmt.Errorf("add column %s: %w", col.field, err)
		}
		log.Printf("[db] added column %T.%s", col.model, col.field)
	}
	if err := ensureProductIndexes(db); err != nil {
		return err
	}
	return relaxUserEmailUniqueness(db)
}

// relaxUserEmailUniqueness は、旧バージョンで作られた users.email のUNIQUE制約を外す。
//
// 「既にアカウントがあるか」はFirebaseユーザー(firebase_uid)のプロフィール登録有無で判断する方針のため、
// メールアドレスのUNIQUE制約があると、過去のテストデータや作り直したFirebaseアカウントの古い行が残っている
// だけで新規登録が失敗してしまう。(メールアドレスの一意性はFirebase Authenticationが保証する)
func relaxUserEmailUniqueness(db *gorm.DB) error {
	var uniqueIndexes []string
	err := db.Raw(`
		SELECT INDEX_NAME
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'users'
		GROUP BY INDEX_NAME
		HAVING COUNT(*) = 1
		   AND MAX(COLUMN_NAME) = 'email'
		   AND MAX(NON_UNIQUE) = 0
		   AND INDEX_NAME <> 'PRIMARY'`).Scan(&uniqueIndexes).Error
	if err != nil {
		return fmt.Errorf("inspect users email indexes: %w", err)
	}
	for _, name := range uniqueIndexes {
		if !dbNameRe.MatchString(name) { // 識別子として安全な名前だけを扱う
			return fmt.Errorf("unexpected index name %q", name)
		}
		if err := db.Exec("ALTER TABLE users DROP INDEX `" + name + "`").Error; err != nil {
			return fmt.Errorf("drop unique index %s: %w", name, err)
		}
		log.Printf("[db] dropped unique index users.%s (email is no longer unique)", name)
	}

	// 個人情報の暗号化後は、email列に通常のインデックスは作らない(暗号文は毎回変わるので検索に使えない)。
	// 完全一致の検索は email_hash 列のインデックス(dao.MigratePersonalData が作る)を使う。
	return nil
}

func initFirebaseAuth(cfg *config.Config) *firebaseauth.Client {
	ctx := context.Background()

	if cfg.FirebaseProjectID == "" {
		log.Fatal("FIREBASE_PROJECT_ID is required (it must match the Firebase project used by the frontend)")
	}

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
// 失敗してもサーバー全体は止めず、AI機能だけを無効(503)にして起動する。
func initGeminiClient(cfg *config.Config) *ai.GeminiClient {
	ctx := context.Background()

	client, err := ai.NewGeminiClient(ctx, cfg.GeminiProjectID, cfg.GeminiLocation, cfg.GeminiModel, ai.Options{
		ThinkingLevel: cfg.GeminiThinkingLevel,
	})
	if err != nil {
		log.Printf("[warn] AI features disabled: %v", err)
		return nil
	}
	log.Printf("[ai] Gemini ready: project=%s location=%s model=%s", cfg.GeminiProjectID, cfg.GeminiLocation, cfg.GeminiModel)
	return client
}

// ensureProductIndexes は、既存のproductsテーブル(旧バージョンで作成済み)に、検索の並べ替え・絞り込み用のインデックスを補う。
// 新規のDBでは init.sql の CREATE TABLE が作るので、ここでは「無ければ作る」だけを行う。
func ensureProductIndexes(db *gorm.DB) error {
	indexes := []struct {
		model       interface{}
		table, name string
		columns     string
	}{
		{&model.Product{}, "products", "idx_products_list_price", "is_flagged, status, price"},
		{&model.Product{}, "products", "idx_products_list_likes", "is_flagged, status, like_count"},
		{&model.Product{}, "products", "idx_products_seller_list", "seller_id, status, created_at"},
		// 管理画面のログ・ユーザー検索
		{&model.AuditLog{}, "audit_logs", "idx_audit_logs_category_created", "category, created_at"},
		{&model.User{}, "users", "idx_users_status_created", "status, created_at"},
	}
	migrator := db.Migrator()
	for _, idx := range indexes {
		if migrator.HasIndex(idx.model, idx.name) {
			continue
		}
		// テーブル名・索引名・列は上の定数だけ(ユーザー入力ではない)
		if err := db.Exec("CREATE INDEX " + idx.name + " ON " + idx.table + " (" + idx.columns + ")").Error; err != nil {
			return fmt.Errorf("create index %s: %w", idx.name, err)
		}
		log.Printf("[db] created index %s.%s", idx.table, idx.name)
	}
	return nil
}
