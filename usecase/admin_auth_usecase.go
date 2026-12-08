package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"math/big"
	"strconv"
	"strings"
	"time"

	"hackathon-backend/dao"
	"hackathon-backend/model"
)

// AdminAuthConfig は管理画面のメールコード認証の設定(環境変数で変えられる)。
type AdminAuthConfig struct {
	CodeTTL        time.Duration // コードの有効期間
	SessionTTL     time.Duration // セッションの最大の長さ(ログインし直しが必要になるまで)
	SessionIdle    time.Duration // 操作が無いまま、このくらい経つとセッションが失効する
	ResendCooldown time.Duration // コードを再送できるようになるまでの間隔
	MaxCodesPerHr  int           // 1時間に送れるコードの数
	MaxAttempts    int           // 1つのコードに対する、入力の試行回数の上限
}

// DefaultAdminAuthConfig は既定値。
func DefaultAdminAuthConfig() AdminAuthConfig {
	return AdminAuthConfig{
		CodeTTL: 10 * time.Minute, SessionTTL: 8 * time.Hour, SessionIdle: 30 * time.Minute,
		ResendCooldown: 60 * time.Second, MaxCodesPerHr: 5, MaxAttempts: 5,
	}
}

// SendCodeResult はコード送信の結果。メールアドレスは、一部を伏せた形で返す。
type SendCodeResult struct {
	MaskedEmail   string `json:"masked_email"`
	ExpiresInSec  int    `json:"expires_in_sec"`
	CooldownInSec int    `json:"cooldown_in_sec"`
}

// VerifyResult はコードの確認が成功したときに発行する、管理画面のセッション。
type VerifyResult struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	IdleSec   int       `json:"idle_sec"`
}

// AdminSessionStatus は、いまのセッションの状態(管理画面を開いたときの確認用)。
type AdminSessionStatus struct {
	Verified    bool       `json:"mfa_verified"`
	MaskedEmail string     `json:"masked_email"`
	ExpiresAt   *time.Time `json:"session_expires_at,omitempty"`
}

type AdminAuthUsecase interface {
	SendCode(ctx context.Context, userID uint, ip string) (*SendCodeResult, error)
	VerifyCode(userID uint, code, ip string) (*VerifyResult, error)
	// CheckSession は、リクエストのセッションが有効か確認し、最終利用時刻を更新する。無効なら ErrAdminMFARequired。
	CheckSession(userID uint, token string) error
	Status(userID uint, token string) (*AdminSessionStatus, error)
	Logout(userID uint, token string) error
	RevokeUserSessions(userID uint) error
	// ConsumeReauth は、重要な操作の再ログイン(Firebaseの認証時刻)を、1つの操作のために使う。
	// すでに使われた再ログインなら false(その操作は、もう一度パスワードの再入力が必要)。
	ConsumeReauth(userID uint, token string, authTime int64) (bool, error)
	// Start は、期限切れ・失効したものを定期的に削除する処理を始める。
	Start()
}

type adminAuthUsecase struct {
	cfg         AdminAuthConfig
	dao         dao.AdminAuthDAO
	users       dao.UserDAO
	outbox      dao.OutboxDAO
	identity    IdentityProvider
	mailEnabled bool
	siteName    string
}

func NewAdminAuthUsecase(cfg AdminAuthConfig, authDAO dao.AdminAuthDAO, users dao.UserDAO, outbox dao.OutboxDAO,
	identity IdentityProvider, mailEnabled bool) AdminAuthUsecase {
	return &adminAuthUsecase{cfg: cfg, dao: authDAO, users: users, outbox: outbox,
		identity: identity, mailEnabled: mailEnabled, siteName: "フリマアプリ"}
}

// maskEmail は "taro@example.com" を "t***@example.com" の形にする。
func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	local := []rune(email[:at])
	return string(local[:1]) + "***" + email[at:]
}

func randomDigits6() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func hashCode(salt string, userID uint, code string) string {
	sum := sha256.Sum256([]byte(salt + ":" + strconv.FormatUint(uint64(userID), 10) + ":" + code))
	return hex.EncodeToString(sum[:])
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// normalizeCode は、全角数字を半角にし、前後・途中の空白を除く。6桁の数字でなければ空文字。
func normalizeCode(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '０' && r <= '９':
			b.WriteRune('0' + (r - '０'))
		case r == ' ' || r == '　' || r == '-':
		default:
			return ""
		}
	}
	if b.Len() != 6 {
		return ""
	}
	return b.String()
}

func (u *adminAuthUsecase) SendCode(ctx context.Context, userID uint, ip string) (*SendCodeResult, error) {
	if !u.mailEnabled {
		return nil, ErrMailNotConfigured
	}
	user, err := u.users.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotFound
	}
	// 再ログイン(パスワードの再入力)が必要な操作があるため、パスワードでログインできるアカウントだけが使える
	hasPassword, err := u.identity.HasPassword(ctx, user.FirebaseUID)
	if err != nil {
		return nil, err
	}
	if !hasPassword {
		return nil, ErrAdminPasswordRequired
	}

	now := time.Now()
	if last, err := u.dao.LastChallengeAt(userID); err != nil {
		return nil, err
	} else if last != nil && now.Sub(*last) < u.cfg.ResendCooldown {
		return nil, ErrMFACooldown
	}
	if n, err := u.dao.CountChallengesSince(userID, now.Add(-time.Hour)); err != nil {
		return nil, err
	} else if int(n) >= u.cfg.MaxCodesPerHr {
		return nil, ErrMFATooMany
	}

	code, err := randomDigits6()
	if err != nil {
		return nil, err
	}
	salt, err := randomToken(12)
	if err != nil {
		return nil, err
	}
	ch := &model.AdminMFAChallenge{
		UserID: userID, CodeHash: hashCode(salt, userID, code), Salt: salt,
		ExpiresAt: now.Add(u.cfg.CodeTTL), IP: ip, CreatedAt: now,
	}
	if err := u.dao.CreateChallenge(ch); err != nil {
		return nil, err
	}
	minutes := int(u.cfg.CodeTTL / time.Minute)
	body := "管理画面にログインするための認証コードです。\n\n" +
		"認証コード: " + code + "\n\n" +
		"有効期限: " + strconv.Itoa(minutes) + "分間(1回だけ使えます)\n\n" +
		"このコードは、他の人に教えないでください。運営からコードをお尋ねすることはありません。\n" +
		"心当たりがない場合は、このメールを破棄し、パスワードを変更してください。\n" +
		"このメールは送信専用です。返信しても届きません。"
	if err := u.outbox.Enqueue([]model.EmailOutbox{{
		ToEmail: user.Email, Subject: "【" + u.siteName + "】管理画面の認証コード", Body: body, Kind: "admin_mfa",
	}}); err != nil {
		return nil, err
	}
	return &SendCodeResult{
		MaskedEmail: maskEmail(string(user.Email)), ExpiresInSec: int(u.cfg.CodeTTL / time.Second),
		CooldownInSec: int(u.cfg.ResendCooldown / time.Second),
	}, nil
}

func (u *adminAuthUsecase) VerifyCode(userID uint, rawCode, ip string) (*VerifyResult, error) {
	code := normalizeCode(rawCode)
	if code == "" {
		return nil, invalid("code", "認証コードは6桁の数字で入力してください。")
	}
	now := time.Now()
	ch, err := u.dao.LatestOpenChallenge(userID, now)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, ErrMFACodeInvalid
	}
	// 試行回数を先に消費する(総当たりを防ぐ。上限を超えたら、そのコードはもう使えない)
	allowed, err := u.dao.TryAttempt(ch.ID, u.cfg.MaxAttempts)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrMFACodeInvalid
	}
	expected := hashCode(ch.Salt, userID, code)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(ch.CodeHash)) != 1 {
		return nil, ErrMFACodeInvalid
	}
	// 同時に2回送られても、1回しか成功しない
	if ok, err := u.dao.Consume(ch.ID); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrMFACodeInvalid
	}

	// 新しくログインしたら、以前のセッションは失効させる(同時に使えるのは1つ)
	if err := u.dao.RevokeUserSessions(userID, now); err != nil {
		return nil, err
	}
	token, err := randomToken(32)
	if err != nil {
		return nil, err
	}
	session := &model.AdminSession{
		UserID: userID, TokenHash: hashToken(token), IP: ip,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(u.cfg.SessionTTL),
	}
	if err := u.dao.CreateSession(session); err != nil {
		return nil, err
	}
	return &VerifyResult{Token: token, ExpiresAt: session.ExpiresAt, IdleSec: int(u.cfg.SessionIdle / time.Second)}, nil
}

// validSession は、トークンに対応する有効なセッションを返す(無ければ nil)。
func (u *adminAuthUsecase) validSession(userID uint, token string, now time.Time) (*model.AdminSession, error) {
	if token == "" || len(token) > 128 {
		return nil, nil
	}
	s, err := u.dao.FindSession(hashToken(token))
	if err != nil || s == nil {
		return nil, err
	}
	// 本人のセッションであること(他の人のトークンを使い回せない)・失効していない・期限内・操作が途切れすぎていない
	if s.UserID != userID || s.RevokedAt != nil || !now.Before(s.ExpiresAt) || now.Sub(s.LastSeenAt) > u.cfg.SessionIdle {
		return nil, nil
	}
	return s, nil
}

func (u *adminAuthUsecase) CheckSession(userID uint, token string) error {
	now := time.Now()
	s, err := u.validSession(userID, token, now)
	if err != nil {
		return err
	}
	if s == nil {
		return ErrAdminMFARequired
	}
	// 最終利用時刻の更新は、毎回でなくてよい(DBへの書き込みを減らす)
	if now.Sub(s.LastSeenAt) > time.Minute {
		_ = u.dao.TouchSession(s.ID, now)
	}
	return nil
}

func (u *adminAuthUsecase) ConsumeReauth(userID uint, token string, authTime int64) (bool, error) {
	if token == "" || authTime <= 0 {
		return false, nil
	}
	return u.dao.ConsumeReauth(hashToken(token), userID, authTime)
}

func (u *adminAuthUsecase) Status(userID uint, token string) (*AdminSessionStatus, error) {
	user, err := u.users.FindByID(userID)
	if err != nil {
		return nil, err
	}
	st := &AdminSessionStatus{}
	if user != nil {
		st.MaskedEmail = maskEmail(string(user.Email))
	}
	s, err := u.validSession(userID, token, time.Now())
	if err != nil {
		return nil, err
	}
	if s != nil {
		st.Verified = true
		exp := s.ExpiresAt
		st.ExpiresAt = &exp
	}
	return st, nil
}

func (u *adminAuthUsecase) Logout(userID uint, token string) error {
	s, err := u.validSession(userID, token, time.Now())
	if err != nil || s == nil {
		return err
	}
	return u.dao.RevokeSession(s.ID, time.Now())
}

func (u *adminAuthUsecase) RevokeUserSessions(userID uint) error {
	return u.dao.RevokeUserSessions(userID, time.Now())
}

func (u *adminAuthUsecase) Start() {
	go func() {
		for {
			// 期限切れ・失効から1日たったものを削除する
			if n, err := u.dao.PurgeOld(time.Now().Add(-24 * time.Hour)); err != nil {
				log.Printf("[admin-auth] purge failed: %v", err)
			} else if n > 0 {
				log.Printf("[admin-auth] purged %d old rows", n)
			}
			time.Sleep(6 * time.Hour)
		}
	}()
}
