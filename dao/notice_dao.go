package dao

import (
	"time"

	"hackathon-backend/model"
	"hackathon-backend/secure"

	"gorm.io/gorm"
)

// UserNotice は、利用者に見せるお知らせ(既読の状態つき)。
type UserNotice struct {
	ID        uint      `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	IsRead    bool      `json:"is_read"`
}

// AdminNotice は、管理画面のお知らせ一覧の1行。
type AdminNotice struct {
	ID             uint        `json:"id"`
	Title          string      `json:"title"`
	Body           string      `json:"body"`
	TargetType     string      `json:"target_type"`
	TargetUserID   *uint       `json:"target_user_id,omitempty"`
	TargetUsername secure.Text `json:"target_username"`
	CreatedBy      uint        `json:"created_by"`
	CreatedByName  secure.Text `json:"created_by_name"`
	SendEmail      bool        `json:"send_email"`
	CreatedAt      time.Time   `json:"created_at"`
	ReadCount      int64       `json:"read_count"`
}

type NoticeDAO interface {
	Create(n *model.Notice) error
	// ListForUser はユーザーに届いたお知らせ(全体向け: 登録後のもの / 個別: 自分宛て)を、新しい順に返す。
	ListForUser(userID uint, registeredAt time.Time, page, limit int) ([]UserNotice, int64, error)
	CountUnread(userID uint, registeredAt time.Time) (int64, error)
	// MarkRead は、自分に届いたお知らせを既読にする。届いていないお知らせのIDなら、何もしない(false)。
	MarkRead(userID uint, registeredAt time.Time, noticeID uint) (bool, error)
	MarkAllRead(userID uint, registeredAt time.Time) error
	ListAll(page, limit int) ([]AdminNotice, int64, error)
}

type noticeDAO struct{ db *gorm.DB }

func NewNoticeDAO(db *gorm.DB) NoticeDAO { return &noticeDAO{db: db} }

// visibleToUser は「そのユーザーに届いているお知らせ」の条件(引数: 登録日時, ユーザーID)。
const visibleToUser = `((n.target_type = 'all' AND n.created_at >= ?) OR (n.target_type = 'user' AND n.target_user_id = ?))`

func (d *noticeDAO) Create(n *model.Notice) error { return d.db.Create(n).Error }

func (d *noticeDAO) ListForUser(userID uint, registeredAt time.Time, page, limit int) ([]UserNotice, int64, error) {
	var total int64
	if err := d.db.Raw("SELECT COUNT(*) FROM notices n WHERE "+visibleToUser, registeredAt, userID).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []UserNotice
	err := d.db.Raw(`
		SELECT n.id AS id, n.title AS title, n.body AS body, n.created_at AS created_at,
		       (r.user_id IS NOT NULL) AS is_read
		FROM notices n
		LEFT JOIN notice_reads r ON r.notice_id = n.id AND r.user_id = ?
		WHERE `+visibleToUser+`
		ORDER BY n.created_at DESC, n.id DESC LIMIT ? OFFSET ?`,
		userID, registeredAt, userID, limit, (page-1)*limit).Scan(&rows).Error
	return rows, total, err
}

func (d *noticeDAO) CountUnread(userID uint, registeredAt time.Time) (int64, error) {
	var n int64
	err := d.db.Raw(`
		SELECT COUNT(*) FROM notices n
		WHERE `+visibleToUser+`
		  AND NOT EXISTS (SELECT 1 FROM notice_reads r WHERE r.notice_id = n.id AND r.user_id = ?)`,
		registeredAt, userID, userID).Scan(&n).Error
	return n, err
}

func (d *noticeDAO) MarkRead(userID uint, registeredAt time.Time, noticeID uint) (bool, error) {
	res := d.db.Exec(`
		INSERT IGNORE INTO notice_reads (notice_id, user_id, read_at)
		SELECT n.id, ?, NOW(6) FROM notices n WHERE n.id = ? AND `+visibleToUser,
		userID, noticeID, registeredAt, userID)
	return res.RowsAffected > 0, res.Error
}

func (d *noticeDAO) MarkAllRead(userID uint, registeredAt time.Time) error {
	return d.db.Exec(`
		INSERT IGNORE INTO notice_reads (notice_id, user_id, read_at)
		SELECT n.id, ?, NOW(6) FROM notices n WHERE `+visibleToUser,
		userID, registeredAt, userID).Error
}

func (d *noticeDAO) ListAll(page, limit int) ([]AdminNotice, int64, error) {
	var total int64
	if err := d.db.Model(&model.Notice{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []AdminNotice
	err := d.db.Raw(`
		SELECT n.id AS id, n.title AS title, n.body AS body, n.target_type AS target_type,
		       n.target_user_id AS target_user_id, COALESCE(tu.username, '') AS target_username,
		       n.created_by AS created_by, COALESCE(cu.username, '') AS created_by_name,
		       n.send_email AS send_email, n.created_at AS created_at,
		       (SELECT COUNT(*) FROM notice_reads r WHERE r.notice_id = n.id) AS read_count
		FROM notices n
		LEFT JOIN users tu ON tu.id = n.target_user_id
		LEFT JOIN users cu ON cu.id = n.created_by
		ORDER BY n.created_at DESC, n.id DESC LIMIT ? OFFSET ?`, limit, (page-1)*limit).Scan(&rows).Error
	return rows, total, err
}
