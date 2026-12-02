package usecase

import (
	"strings"
	"testing"
	"time"

	"hackathon-backend/model"
)

// fakeAuthDAO はメモリ上の AdminAuthDAO(DBなしで、認証の流れをテストするため)。
type fakeAuthDAO struct {
	challenge *model.AdminMFAChallenge
	sessions  map[string]*model.AdminSession
	nextID    uint64
}

func newFakeAuthDAO() *fakeAuthDAO { return &fakeAuthDAO{sessions: map[string]*model.AdminSession{}} }

func (f *fakeAuthDAO) CreateChallenge(c *model.AdminMFAChallenge) error {
	f.nextID++
	c.ID = f.nextID
	f.challenge = c
	return nil
}
func (f *fakeAuthDAO) LastChallengeAt(uint) (*time.Time, error)            { return nil, nil }
func (f *fakeAuthDAO) CountChallengesSince(uint, time.Time) (int64, error) { return 0, nil }
func (f *fakeAuthDAO) LatestOpenChallenge(userID uint, now time.Time) (*model.AdminMFAChallenge, error) {
	c := f.challenge
	if c == nil || c.UserID != userID || c.ConsumedAt != nil || !c.ExpiresAt.After(now) {
		return nil, nil
	}
	return c, nil
}
func (f *fakeAuthDAO) TryAttempt(id uint64, max int) (bool, error) {
	c := f.challenge
	if c == nil || c.ID != id || c.ConsumedAt != nil || c.Attempts >= max {
		return false, nil
	}
	c.Attempts++
	return true, nil
}
func (f *fakeAuthDAO) Consume(id uint64) (bool, error) {
	c := f.challenge
	if c == nil || c.ID != id || c.ConsumedAt != nil {
		return false, nil
	}
	now := time.Now()
	c.ConsumedAt = &now
	return true, nil
}
func (f *fakeAuthDAO) CreateSession(s *model.AdminSession) error {
	f.nextID++
	s.ID = f.nextID
	f.sessions[s.TokenHash] = s
	return nil
}
func (f *fakeAuthDAO) FindSession(h string) (*model.AdminSession, error) { return f.sessions[h], nil }
func (f *fakeAuthDAO) TouchSession(id uint64, now time.Time) error       { return nil }
func (f *fakeAuthDAO) RevokeSession(id uint64, now time.Time) error {
	for _, s := range f.sessions {
		if s.ID == id {
			s.RevokedAt = &now
		}
	}
	return nil
}
func (f *fakeAuthDAO) RevokeUserSessions(userID uint, now time.Time) error {
	for _, s := range f.sessions {
		if s.UserID == userID && s.RevokedAt == nil {
			s.RevokedAt = &now
		}
	}
	return nil
}
func (f *fakeAuthDAO) ConsumeReauth(tokenHash string, userID uint, authTime int64) (bool, error) {
	s := f.sessions[tokenHash]
	if s == nil || s.UserID != userID || s.RevokedAt != nil || s.ReauthAuthTime >= authTime {
		return false, nil
	}
	s.ReauthAuthTime = authTime
	return true, nil
}
func (f *fakeAuthDAO) PurgeOld(time.Time) (int64, error) { return 0, nil }

// issue は、コード「123456」の認証コードを発行した状態にする。
func issue(f *fakeAuthDAO, userID uint, ttl time.Duration) {
	salt := "salt"
	_ = f.CreateChallenge(&model.AdminMFAChallenge{
		UserID: userID, Salt: salt, CodeHash: hashCode(salt, userID, "123456"), ExpiresAt: time.Now().Add(ttl),
	})
}

func newTestAuth(f *fakeAuthDAO) *adminAuthUsecase {
	return &adminAuthUsecase{cfg: DefaultAdminAuthConfig(), dao: f}
}

func TestNormalizeCode(t *testing.T) {
	cases := map[string]string{
		"123456": "123456", " 123 456 ": "123456", "１２３４５６": "123456", "123-456": "123456",
		"12345": "", "1234567": "", "12a456": "", "": "", "123456\n": "",
	}
	for in, want := range cases {
		// 改行は許さない(空白と区別できる形で拒否する)
		if got := normalizeCode(in); got != want {
			t.Errorf("normalizeCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskEmail(t *testing.T) {
	if got := maskEmail("taro@example.com"); got != "t***@example.com" {
		t.Error(got)
	}
	if got := maskEmail("invalid"); got != "***" {
		t.Error(got)
	}
}

func TestVerifyCode_SuccessCreatesSessionOnce(t *testing.T) {
	f := newFakeAuthDAO()
	u := newTestAuth(f)
	issue(f, 1, 10*time.Minute)

	res, err := u.VerifyCode(1, "123456", "1.2.3.4")
	if err != nil || res.Token == "" {
		t.Fatalf("verify failed: %v", err)
	}
	if err := u.CheckSession(1, res.Token); err != nil {
		t.Errorf("session should be valid: %v", err)
	}
	// 他のユーザーは、同じトークンを使えない
	if err := u.CheckSession(2, res.Token); err != ErrAdminMFARequired {
		t.Errorf("token must be bound to the user, got %v", err)
	}
	// コードは1回しか使えない
	if _, err := u.VerifyCode(1, "123456", "1.2.3.4"); err != ErrMFACodeInvalid {
		t.Errorf("code must be single-use, got %v", err)
	}
	// トークンはハッシュで保存される(平文は保存しない)
	for h := range f.sessions {
		if strings.Contains(h, res.Token) || h == res.Token {
			t.Error("token stored in plain text")
		}
	}
}

func TestVerifyCode_WrongAndExpired(t *testing.T) {
	f := newFakeAuthDAO()
	u := newTestAuth(f)
	issue(f, 1, 10*time.Minute)
	if _, err := u.VerifyCode(1, "000000", ""); err != ErrMFACodeInvalid {
		t.Errorf("wrong code: %v", err)
	}
	if _, err := u.VerifyCode(1, "abc", ""); err == nil {
		t.Error("non-numeric code must be rejected")
	}
	f2 := newFakeAuthDAO()
	issue(f2, 1, -time.Minute)
	if _, err := newTestAuth(f2).VerifyCode(1, "123456", ""); err != ErrMFACodeInvalid {
		t.Errorf("expired code: %v", err)
	}
}

func TestVerifyCode_LocksAfterMaxAttempts(t *testing.T) {
	f := newFakeAuthDAO()
	u := newTestAuth(f)
	issue(f, 1, 10*time.Minute)
	for i := 0; i < u.cfg.MaxAttempts; i++ {
		_, _ = u.VerifyCode(1, "000000", "")
	}
	// 正しいコードでも、試行回数を使い切ったら通らない
	if _, err := u.VerifyCode(1, "123456", ""); err != ErrMFACodeInvalid {
		t.Errorf("must be locked after max attempts, got %v", err)
	}
}

func TestSession_IdleAndRevoke(t *testing.T) {
	f := newFakeAuthDAO()
	u := newTestAuth(f)
	issue(f, 1, 10*time.Minute)
	res, _ := u.VerifyCode(1, "123456", "")

	// 操作が途切れたセッションは失効する
	for _, s := range f.sessions {
		s.LastSeenAt = time.Now().Add(-u.cfg.SessionIdle - time.Minute)
	}
	if err := u.CheckSession(1, res.Token); err != ErrAdminMFARequired {
		t.Errorf("idle session must expire, got %v", err)
	}
	// 失効(ログアウト・権限の剥奪)
	for _, s := range f.sessions {
		s.LastSeenAt = time.Now()
	}
	if err := u.CheckSession(1, res.Token); err != nil {
		t.Fatal(err)
	}
	_ = u.RevokeUserSessions(1)
	if err := u.CheckSession(1, res.Token); err != ErrAdminMFARequired {
		t.Errorf("revoked session must be rejected, got %v", err)
	}
	if err := u.CheckSession(1, ""); err != ErrAdminMFARequired {
		t.Error("empty token must be rejected")
	}
}

func TestNewLoginRevokesOldSession(t *testing.T) {
	f := newFakeAuthDAO()
	u := newTestAuth(f)
	issue(f, 1, 10*time.Minute)
	first, _ := u.VerifyCode(1, "123456", "")
	issue(f, 1, 10*time.Minute)
	second, _ := u.VerifyCode(1, "123456", "")
	if u.CheckSession(1, first.Token) != ErrAdminMFARequired {
		t.Error("old session must be revoked by a new login")
	}
	if u.CheckSession(1, second.Token) != nil {
		t.Error("new session must be valid")
	}
}

// 重要な操作の再ログインは、1回で1つの操作にしか使えない(同じ認証時刻の使い回し・古い時刻・別人・空のトークンは通らない)
func TestConsumeReauth_OncePerLogin(t *testing.T) {
	f := newFakeAuthDAO()
	u := newTestAuth(f)
	issue(f, 1, 10*time.Minute)
	res, _ := u.VerifyCode(1, "123456", "")

	if ok, _ := u.ConsumeReauth(1, res.Token, 1000); !ok {
		t.Fatal("first use of a re-login must pass")
	}
	if ok, _ := u.ConsumeReauth(1, res.Token, 1000); ok {
		t.Error("the same re-login must not be used twice")
	}
	if ok, _ := u.ConsumeReauth(1, res.Token, 999); ok {
		t.Error("an older re-login must not pass")
	}
	if ok, _ := u.ConsumeReauth(1, res.Token, 1001); !ok {
		t.Error("a newer re-login must pass")
	}
	if ok, _ := u.ConsumeReauth(2, res.Token, 2000); ok {
		t.Error("another user's re-login must not pass")
	}
	if ok, _ := u.ConsumeReauth(1, "", 2000); ok {
		t.Error("empty session token must not pass")
	}
	if ok, _ := u.ConsumeReauth(1, res.Token, 0); ok {
		t.Error("missing auth_time must not pass")
	}
}
