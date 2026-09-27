package config

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config はアプリケーション全体で使う設定値をまとめた構造体。
type Config struct {
	Port     string
	GinMode  string

	AllowedOrigins []string

	DBHost       string
	DBPort       string
	DBUser       string
	DBPassword   string
	DBName       string
	DBSSLMode    string
	DBSocketPath string

	FirebaseCredentialsPath string
	FirebaseProjectID       string

	// GeminiProjectID / GeminiLocation はGemini Enterprise Agent Platform(Vertex AI)呼び出し先。
	// 認証はAPIキーではなくADC(Application Default Credentials)を用いるため、キーは保持しない。
	GeminiProjectID string
	GeminiLocation  string
	GeminiModel     string

	CSRFSecret                string
	SessionInactivityTimeout time.Duration
}

// Load は .env を読み込み Config を構築する。
// .env が存在しない場合(本番のCloud Run環境変数運用など)はスキップする。
func Load() *Config {
	if err := godotenv.Load(); err != nil {
		log.Println("[config] .env file not found, falling back to OS environment variables")
	}

	timeoutMinutes, err := strconv.Atoi(getEnv("SESSION_INACTIVITY_TIMEOUT_MINUTES", "30"))
	if err != nil {
		timeoutMinutes = 30
	}

	cfg := &Config{
		Port:    getEnv("PORT", "8080"),
		GinMode: getEnv("GIN_MODE", "debug"),

		AllowedOrigins: splitAndTrim(getEnv("ALLOWED_ORIGINS", "http://localhost:5173")),

		DBHost:       getEnv("DB_HOST", "127.0.0.1"),
		DBPort:       getEnv("DB_PORT", "5432"),
		DBUser:       getEnv("DB_USER", "postgres"),
		DBPassword:   getEnv("DB_PASSWORD", ""),
		DBName:       getEnv("DB_NAME", "flea_market"),
		DBSSLMode:    getEnv("DB_SSLMODE", "disable"),
		DBSocketPath: getEnv("DB_SOCKET_PATH", ""),

		FirebaseCredentialsPath: getEnv("FIREBASE_CREDENTIALS_PATH", ""),
		FirebaseProjectID:       getEnv("FIREBASE_PROJECT_ID", ""),

		GeminiProjectID: getEnv("GEMINI_PROJECT_ID", ""),
		GeminiLocation:  getEnv("GEMINI_LOCATION", "us-central1"),
		GeminiModel:     getEnv("GEMINI_MODEL", "gemini-2.5-flash-lite"),

		CSRFSecret:               getEnv("CSRF_SECRET", "insecure-dev-secret-change-me"),
		SessionInactivityTimeout: time.Duration(timeoutMinutes) * time.Minute,
	}

	return cfg
}

// DSN はGORM(postgres driver)用の接続文字列を返す。
// CloudRun + Cloud SQL Unixソケット接続にも対応する。
func (c *Config) DSN() string {
	if c.DBSocketPath != "" {
		return fmt.Sprintf(
			"host=%s user=%s password=%s dbname=%s sslmode=disable",
			c.DBSocketPath, c.DBUser, c.DBPassword, c.DBName,
		)
	}
	return fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		c.DBHost, c.DBPort, c.DBUser, c.DBPassword, c.DBName, c.DBSSLMode,
	)
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}
