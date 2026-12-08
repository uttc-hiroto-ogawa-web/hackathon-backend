package dao

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/secure"

	"gorm.io/gorm"
)

// 管理画面に見せるユーザーの状態。
const (
	AdminStatusActive    = "active"
	AdminStatusSuspended = "suspended"
	AdminStatusWithdrawn = "withdrawn"
)

// AdminUserSearch は管理画面のユーザー検索の条件(入力の検証は usecase で済んだもの)。
type AdminUserSearch struct {
	// 個人情報は暗号化して保存しているため、キーワードは「ユーザー名またはメールアドレスの完全一致」
	// (または数字ならユーザーID)で探す(部分一致はできない)。
	Keywords []string // すべての語に当てはまるユーザーだけ
	Exclude  []string // 当てはまったら除外する語
	Statuses []string // active / suspended / withdrawn(空ならすべて)
	From, To *time.Time
	Sort     string // created_at | last_login_at
	Order    string // asc | desc
}

// AdminUserRow はユーザー一覧の1行。
type AdminUserRow struct {
	ID           uint        `json:"id"`
	Username     secure.Text `json:"username"`
	Email        secure.Text `json:"email"`
	Name         secure.Text `json:"name"`
	Status       string      `json:"status"`
	Role         string      `json:"role"`
	CreatedAt    time.Time   `json:"created_at"`
	LastLoginAt  *time.Time  `json:"last_login_at"`
	LastActiveAt *time.Time  `json:"last_active_at"`
}

// AdminUserStats はユーザーの利用状況の集計。
type AdminUserStats struct {
	Listings         int64 `json:"listings"`
	OnSale           int64 `json:"on_sale"`
	Sold             int64 `json:"sold"`
	Purchases        int64 `json:"purchases"`
	MessagesSent     int64 `json:"messages_sent"`
	MessagesReceived int64 `json:"messages_received"`
	Likes            int64 `json:"likes"`
}

// UserEmail は一斉配信の宛先。
type UserEmail struct {
	ID    uint
	Email secure.Text
}

type AdminUserDAO interface {
	Search(search AdminUserSearch, page, limit int) ([]AdminUserRow, int64, error)
	// Find は(退会済みも含め)ユーザーを返す。いなければ nil。
	Find(id uint) (*model.User, error)
	FindByUsername(username string) (*model.User, error)
	Stats(id uint) (*AdminUserStats, error)
	SetStatus(id uint, status string) error
	// Withdraw は運営による退会処理。販売中の商品は非表示にする。
	Withdraw(id uint) error
	// Reinstate は運営による退会の取り消し(復旧)。非表示にした商品は元に戻さない。
	Reinstate(id uint) error
	// ListActiveEmails は、一斉配信の宛先(退会・停止していないユーザー)を、IDの昇順で afterID の次から limit 件返す。
	ListActiveEmails(afterID uint, limit int) ([]UserEmail, error)
}

type adminUserDAO struct{ db *gorm.DB }

func NewAdminUserDAO(db *gorm.DB) AdminUserDAO { return &adminUserDAO{db: db} }

const userStatusExpr = `CASE WHEN u.deleted_at IS NOT NULL THEN 'withdrawn' WHEN u.status = 'suspended' THEN 'suspended' ELSE 'active' END`

// ユーザー名は暗号化して保存しているため、ユーザー名での並べ替えはできない。
var userSortColumns = map[string]string{
	"created_at":    "u.created_at",
	"last_login_at": "u.last_login_at",
}

func (d *adminUserDAO) Search(s AdminUserSearch, page, limit int) ([]AdminUserRow, int64, error) {
	where := []string{"1=1"}
	args := []interface{}{}

	// 語ごとの条件。ユーザー名・メールアドレスは鍵つきハッシュ(完全一致)、数字ならユーザーIDでも探す。
	matchTerm := func(term string) (string, []interface{}, error) {
		eh, err := secure.BlindIndex(secure.PurposeEmail, term)
		if err != nil {
			return "", nil, err
		}
		uh, err := secure.BlindIndex(secure.PurposeUsername, term)
		if err != nil {
			return "", nil, err
		}
		parts := []string{"u.email_hash = ?", "u.username_hash = ?"}
		a := []interface{}{eh, uh}
		if id, convErr := strconv.ParseUint(strings.TrimSpace(term), 10, 63); convErr == nil {
			parts = append(parts, "u.id = ?")
			a = append(a, id)
		}
		return "(" + strings.Join(parts, " OR ") + ")", a, nil
	}
	for _, t := range s.Keywords {
		c, a, err := matchTerm(t)
		if err != nil {
			return nil, 0, err
		}
		where = append(where, c)
		args = append(args, a...)
	}
	for _, t := range s.Exclude {
		c, a, err := matchTerm(t)
		if err != nil {
			return nil, 0, err
		}
		where = append(where, "NOT "+c)
		args = append(args, a...)
	}
	if len(s.Statuses) > 0 {
		where = append(where, "("+userStatusExpr+") IN ?")
		args = append(args, s.Statuses)
	}
	if s.From != nil {
		where = append(where, "u.created_at >= ?")
		args = append(args, *s.From)
	}
	if s.To != nil {
		where = append(where, "u.created_at < ?")
		args = append(args, *s.To)
	}
	whereSQL := strings.Join(where, " AND ")

	var total int64
	if err := d.db.Raw("SELECT COUNT(*) FROM users u WHERE "+whereSQL, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}

	col, ok := userSortColumns[s.Sort]
	if !ok {
		col = "u.created_at"
	}
	dir := "DESC"
	if strings.EqualFold(s.Order, "asc") {
		dir = "ASC"
	}
	query := `SELECT u.id AS id, u.username AS username, u.email AS email, u.name AS name,
		(` + userStatusExpr + `) AS status, COALESCE(r.role, '') AS role,
		u.created_at AS created_at, u.last_login_at AS last_login_at, u.last_active_at AS last_active_at
		FROM users u LEFT JOIN admin_roles r ON r.user_id = u.id
		WHERE ` + whereSQL + ` ORDER BY ` + col + ` ` + dir + `, u.id DESC LIMIT ? OFFSET ?`
	var rows []AdminUserRow
	if err := d.db.Raw(query, append(args, limit, (page-1)*limit)...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (d *adminUserDAO) Find(id uint) (*model.User, error) {
	var u model.User
	err := d.db.Where("id = ?", id).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &u, err
}

func (d *adminUserDAO) FindByUsername(username string) (*model.User, error) {
	h, err := secure.BlindIndex(secure.PurposeUsername, username)
	if err != nil {
		return nil, err
	}
	if h == "" {
		return nil, nil
	}
	var u model.User
	err = d.db.Where("username_hash = ? AND deleted_at IS NULL", h).Order("id ASC").First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &u, err
}

func (d *adminUserDAO) Stats(id uint) (*AdminUserStats, error) {
	var st AdminUserStats
	err := d.db.Raw(`
		SELECT
		  (SELECT COUNT(*) FROM products WHERE seller_id = ?) AS listings,
		  (SELECT COUNT(*) FROM products WHERE seller_id = ? AND status = 'on_sale') AS on_sale,
		  (SELECT COUNT(*) FROM products WHERE seller_id = ? AND status = 'sold') AS sold,
		  (SELECT COUNT(*) FROM purchases WHERE buyer_id = ?) AS purchases,
		  (SELECT COUNT(*) FROM messages WHERE sender_id = ?) AS messages_sent,
		  (SELECT COUNT(*) FROM messages WHERE receiver_id = ?) AS messages_received,
		  (SELECT COUNT(*) FROM likes WHERE user_id = ?) AS likes`,
		id, id, id, id, id, id, id).Scan(&st).Error
	return &st, err
}

func (d *adminUserDAO) SetStatus(id uint, status string) error {
	return d.db.Model(&model.User{}).Where("id = ?", id).Update("status", status).Error
}

func (d *adminUserDAO) Withdraw(id uint) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		if err := tx.Model(&model.User{}).Where("id = ?", id).
			Updates(map[string]interface{}{"deleted_at": now, "deleted_by_admin": true}).Error; err != nil {
			return err
		}
		// 退会したユーザーの販売中の商品は、買えないよう非表示にする(売却済みは取引記録として残す)
		return tx.Model(&model.Product{}).
			Where("seller_id = ? AND status = ?", id, model.StatusOnSale).
			Update("status", model.StatusHidden).Error
	})
}

func (d *adminUserDAO) Reinstate(id uint) error {
	return d.db.Model(&model.User{}).Where("id = ?", id).
		Updates(map[string]interface{}{"deleted_at": nil, "deleted_by_admin": false}).Error
}

func (d *adminUserDAO) ListActiveEmails(afterID uint, limit int) ([]UserEmail, error) {
	var rows []UserEmail
	err := d.db.Raw(`SELECT id AS id, email AS email FROM users
		WHERE id > ? AND deleted_at IS NULL AND status = 'active' AND email <> ''
		ORDER BY id ASC LIMIT ?`, afterID, limit).Scan(&rows).Error
	return rows, err
}
