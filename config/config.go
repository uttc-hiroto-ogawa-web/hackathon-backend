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
	// GeminiThinkingLevel はGemini 3系の思考量(low/medium/high)。空なら指定しない。
	GeminiThinkingLevel string

	// ModerationFailOpen がtrueなら、AIで出品を審査できないとき(AI未設定・障害)に出品を通す。
	// 既定(false)は、審査できない間は出品を受け付けない。ローカル開発でGeminiを使わない場合だけtrueにする。
	ModerationFailOpen bool

	// ---- 価格分布(公式の商品検索API) ----
	// 認証情報が未設定のサイトは「未設定」として扱われ、画面にも「データ未取得」と表示される。
	RakutenApplicationID string
	RakutenAccessKey     string
	// RakutenReferer は楽天ウェブサービスのアプリ登録で指定した「許可されたWebサイト」のURL(Refererとして送る)
	RakutenReferer  string
	RakutenEndpoint string
	YahooAppID      string
	// PriceCacheTTL は商品ごとの価格分布を保存しておく期間(外部APIの利用量とAI費用を抑える)
	PriceCacheTTL time.Duration

	// FFmpegPath / FFprobePath は商品動画の短縮に使う実行ファイル(PATH上の名前でも可)。
	FFmpegPath  string
	FFprobePath string
	// MaxConcurrentVideoJobs は同時に処理する動画の数(メモリ・CPUを守る)。
	MaxConcurrentVideoJobs int

	// AIDailyTokenLimit は1ユーザーの1日のAI利用上限(トークン)。0なら「1商品の出品の最大利用量×3」(usecase.DefaultAIDailyTokenLimit)。
	AIDailyTokenLimit int64
	// AuditRetentionDays は操作ログ(監査ログ)を残す日数。これより古いものは自動で削除する。
	// 未設定・不正・0以下のときは既定の90日(個人情報を含むログを、期限なく残さないため)。
	AuditRetentionDays int

	// ---- 管理画面・メール ----
	// SMTPHost が空ならメールは送れない(お知らせ・異常検知のメール通知だけが無効になり、他は動く)。
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	// MailFrom は送信元(no-reply)のアドレス。MailFromName は表示名。
	MailFrom     string
	MailFromName string
	// FrontendURL はメール本文に載せるサイトのURL。
	FrontendURL string
	// AdminBootstrapEmails は、管理運用者が1人もいないときだけ、起動時に管理運用者にするユーザーのメールアドレス。
	AdminBootstrapEmails []string
	// ---- 管理画面の認証(Phase 14) ----
	// AdminMFACodeTTL はメールの認証コードの有効期間、AdminSessionTTL は管理画面のセッションの最大の長さ、
	// AdminSessionIdle は操作が無いまま失効するまでの時間、AdminReauthWindow は重要な操作の前に求めるパスワード再入力の有効期間。
	AdminMFACodeTTL   time.Duration
	AdminSessionTTL   time.Duration
	AdminSessionIdle  time.Duration
	AdminReauthWindow time.Duration
	// MaintenanceDefaultOn は、メンテナンスモードの初期状態(管理画面で一度も切り替えていないとき)。既定はON。
	MaintenanceDefaultOn bool

	// ---- 多言語対応(DeepL。Phase 15) ----
	// DeepLAPIKey が空なら翻訳機能は無効(言語の切り替えが表示されず、日本語だけで動く)。
	// キーの末尾が「:fx」なら無料プラン、そうでなければ有料プランのURLを使う(DeepLAPIURLで上書きできる)。
	DeepLAPIKey string
	DeepLAPIURL string
	// AdminCancelListingsOnStart がtrue(既定)のとき、起動時に、すでに管理者になっているユーザーの未売却の出品を取り消す。
	AdminCancelListingsOnStart bool
	// DeepLStyleRules がtrueのとき、管理画面の「カスタムルール」をDeepLのスタイルルールへ反映する(有料プランのみ)。
	DeepLStyleRules bool
	// 翻訳に使える文字数(DeepLへ送る分)の、1日あたりの上限。ログイン中のユーザー・未ログイン(IPごと)・サイト全体。
	TranslateUserDailyChars   int
	TranslateAnonDailyChars   int
	TranslateGlobalDailyChars int

	// MaxConcurrentRequests は同時に処理するリクエスト数の上限(超えると503 SERVICE_OVERLOADED)。0で無効。
	MaxConcurrentRequests int

	// SessionInactivityTimeout を超えて操作が無いセッションは401(SESSION_TIMEOUT)で拒否する。
	SessionInactivityTimeout time.Duration

	// DataEncryptionKey / DataHashKey は、DBの個人情報を暗号化・ハッシュ化する鍵(base64)。
	// 値は .env(ローカル)か Secret Manager(Cloud Run)にだけ置き、ソースコード・init.sql・cloudbuild.yaml には書かない。
	// 紛失するとデータを復元できず、変更すると既存のデータを読めなくなる。必ずバックアップすること。
	DataEncryptionKey string
	DataHashKey       string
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
		GeminiThinkingLevel: getEnv("GEMINI_THINKING_LEVEL", "low"),

		ModerationFailOpen: strings.EqualFold(getEnv("MODERATION_FAIL_OPEN", "false"), "true"),

		RakutenApplicationID: getEnv("RAKUTEN_APPLICATION_ID", ""),
		RakutenAccessKey:     getEnv("RAKUTEN_ACCESS_KEY", ""),
		RakutenReferer:       getEnv("RAKUTEN_REFERER", ""),
		RakutenEndpoint: getEnv("RAKUTEN_API_ENDPOINT",
			"https://openapi.rakuten.co.jp/ichibams/api/IchibaItem/Search/20260701"),
		YahooAppID:    getEnv("YAHOO_APP_ID", ""),
		PriceCacheTTL: time.Duration(atoiOr(getEnv("PRICE_CACHE_HOURS", "24"), 24)) * time.Hour,

		FFmpegPath:             getEnv("FFMPEG_PATH", "ffmpeg"),
		FFprobePath:            getEnv("FFPROBE_PATH", "ffprobe"),
		MaxConcurrentVideoJobs: atoiOr(getEnv("MAX_CONCURRENT_VIDEO_JOBS", "2"), 2),

		AIDailyTokenLimit:  int64(atoiOr(getEnv("AI_DAILY_TOKEN_LIMIT", "0"), 0)),
		AuditRetentionDays: atoiOr(getEnv("AUDIT_RETENTION_DAYS", "90"), 90),

		SMTPHost:             strings.TrimSpace(getEnv("SMTP_HOST", "")),
		SMTPPort:             atoiOr(getEnv("SMTP_PORT", "587"), 587),
		SMTPUsername:         getEnv("SMTP_USERNAME", ""),
		SMTPPassword:         getEnv("SMTP_PASSWORD", ""),
		MailFrom:             strings.TrimSpace(getEnv("MAIL_FROM", "")),
		MailFromName:         getEnv("MAIL_FROM_NAME", "フリマアプリ運営"),
		FrontendURL:          strings.TrimSpace(getEnv("FRONTEND_URL", "")),
		AdminBootstrapEmails: splitList(getEnv("ADMIN_BOOTSTRAP_EMAILS", "")),
		AdminMFACodeTTL:      durationOr("ADMIN_MFA_CODE_MINUTES", 10, 1, 60, time.Minute),
		AdminSessionTTL:      durationOr("ADMIN_SESSION_HOURS", 8, 1, 72, time.Hour),
		AdminSessionIdle:     durationOr("ADMIN_SESSION_IDLE_MINUTES", 30, 5, 480, time.Minute),
		AdminReauthWindow:    durationOr("ADMIN_REAUTH_MINUTES", 5, 1, 30, time.Minute),
		MaintenanceDefaultOn: !strings.EqualFold(strings.TrimSpace(getEnv("MAINTENANCE_DEFAULT_ON", "true")), "false"),

		DeepLAPIKey:                strings.TrimSpace(getEnv("DEEPL_API_KEY", "")),
		DeepLAPIURL:                strings.TrimSpace(getEnv("DEEPL_API_URL", "")),
		AdminCancelListingsOnStart: !strings.EqualFold(strings.TrimSpace(getEnv("ADMIN_CANCEL_LISTINGS_ON_START", "true")), "false"),
		DeepLStyleRules:            strings.EqualFold(strings.TrimSpace(getEnv("DEEPL_STYLE_RULES", "false")), "true"),
		TranslateUserDailyChars:    atoiOr(getEnv("TRANSLATE_USER_DAILY_CHARS", "30000"), 30000),
		TranslateAnonDailyChars:    atoiOr(getEnv("TRANSLATE_ANON_DAILY_CHARS", "10000"), 10000),
		TranslateGlobalDailyChars:  atoiOr(getEnv("TRANSLATE_GLOBAL_DAILY_CHARS", "150000"), 150000),

		MaxConcurrentRequests: atoiOr(getEnv("MAX_CONCURRENT_REQUESTS", "200"), 200),

		SessionInactivityTimeout: time.Duration(timeoutMinutes) * time.Minute,

		DataEncryptionKey: strings.TrimSpace(os.Getenv("DATA_ENCRYPTION_KEY")),
		DataHashKey:       strings.TrimSpace(os.Getenv("DATA_HASH_KEY")),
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

func atoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// splitList はカンマ区切りの文字列を、空白・空要素を除いたリストにする。
func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// durationOr は、環境変数(整数)を unit 単位の時間として読む。未設定・不正・範囲外なら既定値にする(安全側の既定値へ戻す)。
func durationOr(key string, def, min, max int, unit time.Duration) time.Duration {
	n := atoiOr(getEnv(key, strconv.Itoa(def)), def)
	if n < min || n > max {
		log.Printf("[config] %s=%d is out of range (%d-%d); using %d", key, n, min, max, def)
		n = def
	}
	return time.Duration(n) * unit
}
