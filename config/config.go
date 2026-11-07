package config

import (
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/joho/godotenv"
)

// Config はアプリケーション全体で使う設定値をまとめた構造体。
type Config struct {
	Port    string
	GinMode string

	AllowOrigins []string

	// DB接続。Cloud Run + Cloud SQL では DBSocketPath(/cloudsql/PROJECT:REGION:INSTANCE)を使い、
	// ローカル開発では DBHost / DBPort(TCP)を使う。
	DBUser       string
	DBPassword   string
	DBSocketPath string
	DBHost       string
	DBPort       string
	DBName       string

	FirebaseCredentialsPath string
	FirebaseProjectID       string

	// GeminiProjectID / GeminiLocation はGemini Enterprise Agent Platform(Vertex AI)呼び出し先。
	// 認証はAPIキーではなくADC(Application Default Credentials)を用いるため、キーは保持しない。
	GeminiProjectID string
	GeminiLocation  string
	GeminiModel     string
	// GeminiFallbackModel は主モデルが404のときに再試行するモデル(任意)。
	GeminiFallbackModel string
	// GeminiThinkingLevel はGemini 3系の思考量(low/medium/high)。空なら指定しない。
	GeminiThinkingLevel string

	// SessionInactivityTimeout を超えて操作が無いセッションは401(SESSION_TIMEOUT)で拒否する。
	SessionInactivityTimeout time.Duration
}

// Load は .env を読み込み Config を構築する。
// .env が存在しない場合(本番のCloud Run環境変数運用など)はスキップする。
func Load() *Config {
	if err := godotenv.Load(); err != nil {
		log.Println("[config] .env file not found, falling back to OS environment variables")
	}

	timeoutMinutes, err := strconv.Atoi(getEnv("SESSION_INACTIVITY_TIMEOUT_MINUTES", "30"))
	if err != nil || timeoutMinutes <= 0 {
		timeoutMinutes = 30
	}

	allowOrigins := splitAndTrim(getEnv("ALLOW_ORIGINS", ""))
	if len(allowOrigins) == 0 {
		// 空のままだとCORSミドルウェアの初期化がpanicするため、ローカル開発用の既定値を入れる。
		log.Println("[config] ALLOW_ORIGINS is empty; defaulting to http://localhost:3000")
		allowOrigins = []string{"http://localhost:3000"}
	}

	cfg := &Config{
		Port:    getEnv("PORT", "8080"),
		GinMode: getEnv("GIN_MODE", "debug"),

		AllowOrigins: allowOrigins,

		DBUser:       getEnv("DB_USER", "root"),
		DBPassword:   getEnv("DB_PASSWORD", ""),
		DBSocketPath: getEnv("DB_SOCKET_PATH", ""),
		DBHost:       getEnv("DB_HOST", "127.0.0.1"),
		DBPort:       getEnv("DB_PORT", "3306"),
		DBName:       getEnv("DB_NAME", "hackathon"),

		FirebaseCredentialsPath: getEnv("FIREBASE_CREDENTIALS_PATH", ""),
		FirebaseProjectID:       getEnv("FIREBASE_PROJECT_ID", ""),

		GeminiProjectID:     getEnv("GEMINI_PROJECT_ID", ""),
		GeminiLocation:      getEnv("GEMINI_LOCATION", "global"),
		GeminiModel:         getEnv("GEMINI_MODEL", "gemini-3.5-flash-lite"),
		GeminiFallbackModel: getEnv("GEMINI_FALLBACK_MODEL", "gemini-3.5-flash-lite"),
		GeminiThinkingLevel: getEnv("GEMINI_THINKING_LEVEL", "low"),

		SessionInactivityTimeout: time.Duration(timeoutMinutes) * time.Minute,
	}

	return cfg
}

// DSN はMySQLの接続文字列を返す。
// withDatabase=false のときはDB名を含めない(DB未作成の状態で CREATE DATABASE を実行するため)。
// パスワードに記号が含まれていても壊れないよう、手組みではなくドライバのFormatDSNを使う。
func (c *Config) DSN(withDatabase bool) string {
	dc := mysqldriver.NewConfig()
	dc.User = c.DBUser
	dc.Passwd = c.DBPassword
	if c.DBSocketPath != "" {
		dc.Net = "unix"
		dc.Addr = c.DBSocketPath
	} else {
		dc.Net = "tcp"
		dc.Addr = net.JoinHostPort(c.DBHost, c.DBPort)
	}
	if withDatabase {
		dc.DBName = c.DBName
	}
	dc.ParseTime = true
	dc.Loc = time.Local
	dc.Timeout = 10 * time.Second
	dc.Params = map[string]string{"charset": "utf8mb4"}
	return dc.FormatDSN()
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// splitAndTrim はカンマ区切りを分割し、前後の空白と末尾の「/」を除く。
// (Originは末尾スラッシュ無しで送られるため、「https://example.com/」と書かれていても一致させる。)
func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimRight(strings.TrimSpace(p), "/")
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
