package test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"hackathon-backend/model"
	"hackathon-backend/secure"
)

// テスト用の固定鍵(本番の鍵ではない)。
func initTestKeys(t *testing.T) {
	t.Helper()
	ek := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	hk := base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210"))
	if err := secure.Init(ek, hk); err != nil {
		t.Fatal(err)
	}
}

func TestSecure_EncryptDecryptRoundTrip(t *testing.T) {
	initTestKeys(t)
	for _, plain := range []string{"a", "山田 太郎", "tokyo+1-2*3@x", strings.Repeat("あ", 50)} {
		enc, err := secure.Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}
		if enc == plain || !secure.IsEncrypted(enc) || (len(plain) > 4 && strings.Contains(enc, plain)) {
			t.Fatalf("not encrypted: %q", enc)
		}
		got, err := secure.Decrypt(enc)
		if err != nil || got != plain {
			t.Fatalf("round trip failed: %q %v", got, err)
		}
	}
}

func TestSecure_SameValueDiffersEveryTime(t *testing.T) {
	initTestKeys(t)
	a, _ := secure.Encrypt("same")
	b, _ := secure.Encrypt("same")
	if a == b {
		t.Fatal("ciphertext must be randomized")
	}
}

func TestSecure_EmptyStaysEmptyAndLegacyPlaintextPassesThrough(t *testing.T) {
	initTestKeys(t)
	if e, _ := secure.Encrypt(""); e != "" {
		t.Fatal("empty must stay empty")
	}
	if p, err := secure.Decrypt("legacy plain"); err != nil || p != "legacy plain" {
		t.Fatalf("legacy value must pass through: %q %v", p, err)
	}
}

func TestSecure_TamperedCiphertextIsRejected(t *testing.T) {
	initTestKeys(t)
	enc, _ := secure.Encrypt("secret")
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, "enc:v1:"))
	raw[len(raw)-1] ^= 0x01
	if _, err := secure.Decrypt("enc:v1:" + base64.StdEncoding.EncodeToString(raw)); err == nil {
		t.Fatal("tampered data must fail")
	}
}

func TestSecure_BlindIndex(t *testing.T) {
	initTestKeys(t)
	a, _ := secure.BlindIndex(secure.PurposeEmail, " Taro@Example.com ")
	b, _ := secure.BlindIndex(secure.PurposeEmail, "taro@example.com")
	c, _ := secure.BlindIndex(secure.PurposeUsername, "taro@example.com")
	if a == "" || a != b {
		t.Fatal("must be case/space insensitive and deterministic")
	}
	if a == c {
		t.Fatal("purposes must be separated")
	}
	if len(a) != 64 {
		t.Fatalf("unexpected length %d", len(a))
	}
	if e, _ := secure.BlindIndex(secure.PurposeEmail, "  "); e != "" {
		t.Fatal("empty must be empty")
	}
}

func TestSecure_TextAndIntScanValueJSON(t *testing.T) {
	initTestKeys(t)
	v, err := secure.Text("東京都1-2-3").Value()
	if err != nil {
		t.Fatal(err)
	}
	var back secure.Text
	if err := back.Scan(v); err != nil || back != "東京都1-2-3" {
		t.Fatalf("text scan: %q %v", back, err)
	}
	if err := back.Scan([]byte(v.(string))); err != nil || back != "東京都1-2-3" {
		t.Fatalf("text scan bytes: %q %v", back, err)
	}
	if err := back.Scan(nil); err != nil || back != "" {
		t.Fatal("nil must be empty")
	}

	iv, _ := secure.Int(25).Value()
	if s, _ := iv.(string); !secure.IsEncrypted(s) {
		t.Fatal("age must be encrypted")
	}
	var age secure.Int
	if err := age.Scan(iv); err != nil || age != 25 {
		t.Fatalf("int scan: %d %v", age, err)
	}
	if err := age.Scan(int64(30)); err != nil || age != 30 { // 移行前の整数列
		t.Fatal("legacy int column must be readable")
	}
	if err := age.Scan("42"); err != nil || age != 42 { // 移行前の文字列
		t.Fatal("legacy plaintext number must be readable")
	}
	if z, _ := secure.Int(0).Value(); z != "" {
		t.Fatal("zero must be stored empty")
	}

	type payload struct {
		Name secure.Text `json:"name"`
		Age  secure.Int  `json:"age"`
	}
	out, _ := json.Marshal(payload{Name: "太郎", Age: 20})
	if string(out) != `{"name":"太郎","age":20}` {
		t.Fatalf("json must be plain: %s", out)
	}
}

func TestSecure_FailsClosedWithoutKeys(t *testing.T) {
	if err := secure.Init("", ""); err == nil {
		t.Fatal("empty keys must be rejected")
	}
	same := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	if err := secure.Init(same, same); err == nil {
		t.Fatal("identical keys must be rejected")
	}
	short := base64.StdEncoding.EncodeToString([]byte("short"))
	if err := secure.Init(short, short+"x"); err == nil {
		t.Fatal("short keys must be rejected")
	}
}

func TestUser_SyncBlindIndexes(t *testing.T) {
	initTestKeys(t)
	u := model.User{Email: "Taro@Example.com", Username: "Taro"}
	if err := u.SyncBlindIndexes(); err != nil {
		t.Fatal(err)
	}
	wantEmail, _ := secure.BlindIndex(secure.PurposeEmail, "taro@example.com")
	wantName, _ := secure.BlindIndex(secure.PurposeUsername, "taro")
	if u.EmailHash != wantEmail || u.UsernameHash != wantName || u.EmailHash == "" {
		t.Fatal("blind indexes must be derived from email/username")
	}
	if strings.Contains(u.EmailHash, "taro") {
		t.Fatal("hash must not contain the value")
	}
	// 値が変わればハッシュも変わる(プロフィール更新でユーザー名を変えたとき)
	u.Username = "Hanako"
	_ = u.SyncBlindIndexes()
	if u.UsernameHash == wantName {
		t.Fatal("hash must follow the new username")
	}
}
