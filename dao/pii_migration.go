package dao

import (
	"fmt"
	"log"
	"regexp"
	"strings"

	"hackathon-backend/model"
	"hackathon-backend/secure"

	"gorm.io/gorm"
)

// 個人情報の暗号化への移行。
//
// 起動のたびに実行する。すでに移行済みのデータには何もしない(何度実行しても安全)ので、
// 「既存のデータを暗号化したものに置き換える」作業は、新しいバージョンを初めて起動したときに自動で終わる。
// データ自体はソースコードにも init.sql にも書かない(DBの中の既存の値を、その場で暗号化するだけ)。

var identRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

const migrateBatch = 200

// piiColumn は、暗号文が入るように広げる列。ddl はこの列の定義(識別子は固定の文字列だけを使う)。
type piiColumn struct {
	table, column, ddl string
	minLen             int
}

var piiColumns = []piiColumn{
	// 暗号文(enc:v1: + base64)は平文より長くなる。住所50文字(最大150バイト)でも512文字に収まる。
	{"users", "email", "VARCHAR(512) NOT NULL DEFAULT ''", 512},
	{"users", "username", "VARCHAR(512) NOT NULL DEFAULT ''", 512},
	{"users", "name", "VARCHAR(512) NOT NULL DEFAULT ''", 512},
	{"users", "furigana", "VARCHAR(512) NOT NULL DEFAULT ''", 512},
	// 年齢は、これまで整数列。暗号文を入れるため文字列列にする(既存の数値は文字列になり、次の処理で暗号化される)
	{"users", "age", "VARCHAR(255) NOT NULL DEFAULT ''", 255},
	{"users", "address", "VARCHAR(512) NOT NULL DEFAULT ''", 512},
	{"purchases", "shipping_address", "VARCHAR(512) NULL", 512},
	{"email_outbox", "to_email", "VARCHAR(512) NOT NULL", 512},
}

// MigratePersonalData は、列を広げ → 既存の個人情報を暗号化し → 検索用ハッシュ列とインデックスを作る。
// 失敗したときは、平文のままサーバーを動かさないよう、呼び出し側(main)で起動を止める。
func MigratePersonalData(db *gorm.DB) error {
	if !secure.Ready() {
		return secure.ErrNotReady
	}
	m := db.Migrator()

	// email列の旧インデックス(平文での検索用)は、暗号化後は役に立たないので外す
	if m.HasIndex(&model.User{}, "idx_users_email") {
		if err := m.DropIndex(&model.User{}, "idx_users_email"); err != nil {
			return fmt.Errorf("drop idx_users_email: %w", err)
		}
	}

	for _, c := range piiColumns {
		if err := widenColumn(db, c); err != nil {
			return err
		}
	}

	nUsers, err := encryptUsers(db)
	if err != nil {
		return fmt.Errorf("encrypt users: %w", err)
	}
	nPurchases, err := encryptColumn(db, "purchases", "shipping_address")
	if err != nil {
		return fmt.Errorf("encrypt purchases: %w", err)
	}
	nOutbox, err := encryptColumn(db, "email_outbox", "to_email")
	if err != nil {
		return fmt.Errorf("encrypt email_outbox: %w", err)
	}
	if nUsers+nPurchases+nOutbox > 0 {
		// 個人情報そのものはログに出さない(件数のみ)
		log.Printf("[security] encrypted existing personal data: users=%d purchases=%d email_outbox=%d", nUsers, nPurchases, nOutbox)
	}

	for _, idx := range []string{"idx_users_email_hash", "idx_users_username_hash"} {
		if !m.HasIndex(&model.User{}, idx) {
			if err := m.CreateIndex(&model.User{}, idx); err != nil {
				return fmt.Errorf("create %s: %w", idx, err)
			}
		}
	}
	return nil
}

// widenColumn は、列が文字列型で十分な長さになるよう、必要なときだけ ALTER する。
func widenColumn(db *gorm.DB, c piiColumn) error {
	if !identRe.MatchString(c.table) || !identRe.MatchString(c.column) {
		return fmt.Errorf("unsafe identifier %s.%s", c.table, c.column)
	}
	var info struct {
		DataType string
		MaxLen   *int64
	}
	err := db.Raw(`SELECT DATA_TYPE AS data_type, CHARACTER_MAXIMUM_LENGTH AS max_len
		FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`, c.table, c.column).Scan(&info).Error
	if err != nil {
		return fmt.Errorf("inspect %s.%s: %w", c.table, c.column, err)
	}
	if info.DataType == "" {
		return nil // 列がない(新規作成直前など)。作成側で正しい定義になる
	}
	if strings.EqualFold(info.DataType, "varchar") && info.MaxLen != nil && *info.MaxLen >= int64(c.minLen) {
		return nil
	}
	// c.table / c.column / c.ddl はこのファイルの固定の文字列(利用者の入力は入らない)
	if err := db.Exec("ALTER TABLE `" + c.table + "` MODIFY COLUMN `" + c.column + "` " + c.ddl).Error; err != nil {
		return fmt.Errorf("widen %s.%s: %w", c.table, c.column, err)
	}
	log.Printf("[security] widened column %s.%s", c.table, c.column)
	return nil
}

// piiUserRow は移行中の users の1行(暗号化されているかどうかを調べるため、生の文字列のまま読む)。
type piiUserRow struct {
	ID                                            uint64
	Email, Username, Name, Furigana, Age, Address string
	EmailHash, UsernameHash                       string
}

// encField は、平文または暗号文から「保存する暗号文」と「平文」を返す。
func encField(v string) (stored, plain string, err error) {
	plain, err = secure.Decrypt(v)
	if err != nil {
		return "", "", err
	}
	if secure.IsEncrypted(v) {
		return v, plain, nil
	}
	stored, err = secure.Encrypt(plain)
	return stored, plain, err
}

func encryptUsers(db *gorm.DB) (int, error) {
	const notEnc = ` NOT LIKE 'enc:v1:%'`
	pending := `(email <> '' AND email` + notEnc + `) OR (username <> '' AND username` + notEnc + `)
		OR (name <> '' AND name` + notEnc + `) OR (furigana <> '' AND furigana` + notEnc + `)
		OR (age <> '' AND age` + notEnc + `) OR (address <> '' AND address` + notEnc + `)
		OR (email <> '' AND email_hash = '') OR (username <> '' AND username_hash = '')`

	total := 0
	var last uint64
	for {
		var rows []piiUserRow
		err := db.Raw(`SELECT id, email, username, name, furigana, age, address, email_hash, username_hash
			FROM users WHERE id > ? AND (`+pending+`) ORDER BY id ASC LIMIT ?`, last, migrateBatch).Scan(&rows).Error
		if err != nil {
			return total, err
		}
		if len(rows) == 0 {
			return total, nil
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			for _, r := range rows {
				email, emailPlain, err := encField(r.Email)
				if err != nil {
					return fmt.Errorf("user %d email: %w", r.ID, err)
				}
				username, usernamePlain, err := encField(r.Username)
				if err != nil {
					return fmt.Errorf("user %d username: %w", r.ID, err)
				}
				name, _, err := encField(r.Name)
				if err != nil {
					return fmt.Errorf("user %d name: %w", r.ID, err)
				}
				furigana, _, err := encField(r.Furigana)
				if err != nil {
					return fmt.Errorf("user %d furigana: %w", r.ID, err)
				}
				address, _, err := encField(r.Address)
				if err != nil {
					return fmt.Errorf("user %d address: %w", r.ID, err)
				}
				age := r.Age
				if !secure.IsEncrypted(age) {
					age = strings.TrimSpace(age)
					if age == "0" { // 旧スキーマの「未設定」(0)は空で持つ
						age = ""
					}
				}
				age, _, err = encField(age)
				if err != nil {
					return fmt.Errorf("user %d age: %w", r.ID, err)
				}
				eh, err := secure.BlindIndex(secure.PurposeEmail, emailPlain)
				if err != nil {
					return err
				}
				uh, err := secure.BlindIndex(secure.PurposeUsername, usernamePlain)
				if err != nil {
					return err
				}
				// updated_at は変えない(移行で「更新された」ことにしない)。生のSQLなので、ここで暗号化済みの値をそのまま書く
				if err := tx.Exec(`UPDATE users SET email = ?, username = ?, name = ?, furigana = ?, age = ?, address = ?,
					email_hash = ?, username_hash = ?, updated_at = updated_at WHERE id = ?`,
					email, username, name, furigana, age, address, eh, uh, r.ID).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += len(rows)
		last = rows[len(rows)-1].ID
	}
}

type idValue struct {
	ID  uint64
	Val string
}

// encryptColumn は、id と1つの文字列列を持つテーブルの、まだ暗号化されていない値を暗号化する。
func encryptColumn(db *gorm.DB, table, column string) (int, error) {
	if !identRe.MatchString(table) || !identRe.MatchString(column) {
		return 0, fmt.Errorf("unsafe identifier %s.%s", table, column)
	}
	col := "`" + column + "`"
	total := 0
	var last uint64
	for {
		var rows []idValue
		// table / column は呼び出し側の固定の文字列(上で文字種も検査済み)
		err := db.Raw("SELECT id AS id, "+col+" AS val FROM `"+table+"` WHERE id > ? AND "+col+" IS NOT NULL AND "+col+
			" <> '' AND "+col+" NOT LIKE 'enc:v1:%' ORDER BY id ASC LIMIT ?", last, migrateBatch).Scan(&rows).Error
		if err != nil {
			return total, err
		}
		if len(rows) == 0 {
			return total, nil
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			for _, r := range rows {
				enc, err := secure.Encrypt(r.Val)
				if err != nil {
					return err
				}
				if err := tx.Exec("UPDATE `"+table+"` SET "+col+" = ? WHERE id = ?", enc, r.ID).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += len(rows)
		last = rows[len(rows)-1].ID
	}
}
