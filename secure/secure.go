// Package secure は、DBに保存する個人情報(氏名・住所・メールアドレス・ユーザー名・年齢など)を守る。
//
// 「ハッシュ化」は元に戻せないため、画面への表示・配送・メール送信に使う項目には使えない。
// そこで次の2つを組み合わせる。
//
//  1. 暗号化(AES-256-GCM): 値そのものを保存する列。読み出すときに自動で復号する(Text / Int 型)。
//     同じ値でも毎回違う暗号文になるので、列を見ても同じ値の人を見分けられない。改ざんも検知できる。
//  2. ブラインドインデックス(HMAC-SHA256によるハッシュ): 「完全一致で探す」ための列(email_hash / username_hash)。
//     暗号文は毎回変わるため検索に使えない。鍵つきハッシュなら、DBが漏れても総当たりで元の値を推測できない。
//
// 鍵は環境変数(.env / Secret Manager)にだけ置き、ソースコードや init.sql には含めない。
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// 暗号文の先頭につける印。鍵を替えるときの世代の見分けと、「まだ暗号化されていない既存データ」の判別に使う。
const prefix = "enc:v1:"

// aad は暗号文を別の用途に流用されないようにするための追加認証データ。
var aad = []byte("flea-market:pii:v1")

// ブラインドインデックスの用途。用途ごとに値が変わるので、メールアドレスとユーザー名のハッシュを取り違えられない。
const (
	PurposeEmail    = "email"
	PurposeUsername = "username"
)

var (
	mu      sync.RWMutex
	gcm     cipher.AEAD
	hashKey []byte
)

// ErrNotReady は鍵が未設定のときのエラー。個人情報を平文で保存してしまわないよう、必ず失敗させる。
var ErrNotReady = errors.New("secure: encryption keys are not initialized")

func decodeKey(name, s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("%s is empty", name)
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%s must be base64 (generate with: openssl rand -base64 32)", name)
}

// Init は暗号化鍵(base64・32バイト)とハッシュ用の鍵(base64・32バイト以上)を設定する。起動時に1回呼ぶ。
func Init(encryptionKeyB64, hashKeyB64 string) error {
	ek, err := decodeKey("DATA_ENCRYPTION_KEY", encryptionKeyB64)
	if err != nil {
		return err
	}
	if len(ek) != 32 {
		return fmt.Errorf("DATA_ENCRYPTION_KEY must decode to exactly 32 bytes (got %d)", len(ek))
	}
	hk, err := decodeKey("DATA_HASH_KEY", hashKeyB64)
	if err != nil {
		return err
	}
	if len(hk) < 32 {
		return fmt.Errorf("DATA_HASH_KEY must decode to at least 32 bytes (got %d)", len(hk))
	}
	if hmac.Equal(ek, hk) {
		return errors.New("DATA_ENCRYPTION_KEY and DATA_HASH_KEY must be different values")
	}
	block, err := aes.NewCipher(ek)
	if err != nil {
		return err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	mu.Lock()
	gcm, hashKey = g, append([]byte(nil), hk...)
	mu.Unlock()
	return nil
}

// Ready は鍵が設定済みか。
func Ready() bool {
	mu.RLock()
	defer mu.RUnlock()
	return gcm != nil && len(hashKey) > 0
}

// IsEncrypted は、値がこのパッケージで暗号化済みの形式かどうか(未暗号化の既存データの判別に使う)。
func IsEncrypted(s string) bool { return strings.HasPrefix(s, prefix) }

// Encrypt は平文を暗号化する。空文字は空文字のまま返す(「未設定」を表すため)。
func Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	mu.RLock()
	g := gcm
	mu.RUnlock()
	if g == nil {
		return "", ErrNotReady
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := g.Seal(nonce, nonce, []byte(plain), aad) // nonce || 暗号文 || 認証タグ
	return prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt は暗号文を復号する。空文字は空文字を返す。
// 暗号化されていない値(このパッケージを導入する前の既存データ)は、そのまま返す。起動時の移行で暗号化される。
// 暗号化済みなのに復号できない(鍵の違い・改ざん)ときはエラーにする。
func Decrypt(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if !IsEncrypted(s) {
		return s, nil
	}
	mu.RLock()
	g := gcm
	mu.RUnlock()
	if g == nil {
		return "", ErrNotReady
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, prefix))
	if err != nil {
		return "", errors.New("secure: malformed ciphertext")
	}
	ns := g.NonceSize()
	if len(raw) < ns+g.Overhead() {
		return "", errors.New("secure: ciphertext too short")
	}
	plain, err := g.Open(nil, raw[:ns], raw[ns:], aad)
	if err != nil {
		return "", errors.New("secure: decryption failed (wrong key or tampered data)")
	}
	return string(plain), nil
}

// BlindIndex は、完全一致検索用のハッシュ(HMAC-SHA256の16進)を返す。
// 前後の空白を除き、英字は小文字にそろえてから計算する(メールアドレス・ユーザー名は大文字小文字を区別しない)。
// 空の値は空文字を返す。
func BlindIndex(purpose, value string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return "", nil
	}
	mu.RLock()
	k := hashKey
	mu.RUnlock()
	if len(k) == 0 {
		return "", ErrNotReady
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte(purpose))
	m.Write([]byte{0})
	m.Write([]byte(v))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// ---- GORM / database/sql で自動的に暗号化・復号する型 ----

func srcString(src interface{}) (string, error) {
	switch v := src.(type) {
	case nil:
		return "", nil
	case string:
		return v, nil
	case []byte:
		return string(v), nil
	default:
		return "", fmt.Errorf("secure: unsupported column type %T", src)
	}
}

// Text は、DBには暗号文で保存し、読み出すと平文になる文字列。JSONでは普通の文字列として扱う。
// 型の実体は string なので、定数(Text("..."))や string(t) で相互に変換できる。
type Text string

func (t Text) String() string { return string(t) }

// Value はDBへ書くときに暗号化する(database/sql の driver.Valuer)。
func (t Text) Value() (driver.Value, error) {
	enc, err := Encrypt(string(t))
	if err != nil {
		return nil, err
	}
	return enc, nil
}

// Scan はDBから読むときに復号する(database/sql の sql.Scanner)。
func (t *Text) Scan(src interface{}) error {
	s, err := srcString(src)
	if err != nil {
		return err
	}
	plain, err := Decrypt(s)
	if err != nil {
		return err
	}
	*t = Text(plain)
	return nil
}

func (t Text) MarshalJSON() ([]byte, error) { return json.Marshal(string(t)) }

func (t *Text) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*t = Text(s)
	return nil
}

// Int は、DBには暗号文で保存し、読み出すと整数になる値(年齢など)。0は「未設定」として空で保存する。JSONでは数値。
type Int int

func (i Int) Value() (driver.Value, error) {
	if i == 0 {
		return "", nil
	}
	enc, err := Encrypt(strconv.Itoa(int(i)))
	if err != nil {
		return nil, err
	}
	return enc, nil
}

func (i *Int) Scan(src interface{}) error {
	if n, ok := src.(int64); ok { // 列がまだ整数型の間(移行前)に読んだ場合
		*i = Int(n)
		return nil
	}
	s, err := srcString(src)
	if err != nil {
		return err
	}
	plain, err := Decrypt(s)
	if err != nil {
		return err
	}
	plain = strings.TrimSpace(plain)
	if plain == "" {
		*i = 0
		return nil
	}
	n, err := strconv.Atoi(plain)
	if err != nil {
		return errors.New("secure: stored number is malformed")
	}
	*i = Int(n)
	return nil
}

func (i Int) MarshalJSON() ([]byte, error) { return []byte(strconv.Itoa(int(i))), nil }

func (i *Int) UnmarshalJSON(b []byte) error {
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	*i = Int(n)
	return nil
}
