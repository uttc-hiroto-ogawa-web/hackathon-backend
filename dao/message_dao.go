package dao

import (
	"time"

	"hackathon-backend/model"
	"hackathon-backend/secure"

	"gorm.io/gorm"
)

type MessageDAO interface {
	Create(message *model.Message) error
	// FindConversation は2者間の会話のうち「最新の limit 件」を、古い順に並べて返す。
	FindConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error)
	// ListConversationPartners はログインユーザーがやり取りしたことのある相手一覧(最新メッセージ付き)を返す。
	ListConversationPartners(userID uint) ([]ConversationSummary, error)
	MarkConversationRead(receiverID, senderID uint) error
	CountUnread(receiverID uint) (int64, error)
}

// ConversationSummary はDM一覧画面用の要約情報。
type ConversationSummary struct {
	PartnerID     uint        `json:"partner_id"`
	PartnerName   secure.Text `json:"partner_name"`
	LastMessage   string      `json:"last_message"`
	LastMessageAt time.Time   `json:"last_message_at"`
	// ProductID/ProductTitle は最新メッセージが紐づく商品(商品への問い合わせの場合)。
	// PartnerAvatarURL は相手のプロフィール画像(退会済みの相手は空)。PartnerDeleted は相手が退会済みか。
	PartnerAvatarURL string  `json:"partner_avatar_url"`
	PartnerDeleted   bool    `json:"partner_deleted"`
	ProductID        *uint   `json:"product_id,omitempty"`
	ProductTitle     *string `json:"product_title,omitempty"`
	UnreadCount      int64   `json:"unread_count"`
}

type messageDAO struct {
	db *gorm.DB
}

func NewMessageDAO(db *gorm.DB) MessageDAO {
	return &messageDAO{db: db}
}

func (d *messageDAO) Create(message *model.Message) error {
	return d.db.Omit("Sender", "Receiver").Create(message).Error
}

func (d *messageDAO) FindConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error) {
	query := d.db.Model(&model.Message{}).Where(
		"((sender_id = ? AND receiver_id = ?) OR (sender_id = ? AND receiver_id = ?))",
		userA, userB, userB, userA,
	)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	offset := (page - 1) * limit

	// 新しい順に取得してから反転する(長い会話でも常に直近のやり取りが表示されるように)。
	var messages []model.Message
	err := query.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&messages).Error
	if err != nil {
		return nil, 0, err
	}
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	return messages, total, nil
}

func (d *messageDAO) ListConversationPartners(userID uint) ([]ConversationSummary, error) {
	var summaries []ConversationSummary

	// 送受信両方向から関わりのある相手IDごとに、直近のメッセージを1件ずつ集約する。
	// 相手の表示名は公開情報であるユーザー名(username)を使う。
	rawQuery := `
		SELECT
			latest.partner_id AS partner_id,
			u.username AS partner_name,
			CASE WHEN u.deleted_at IS NULL THEN COALESCE(u.avatar_url, '') ELSE '' END AS partner_avatar_url,
			(u.deleted_at IS NOT NULL) AS partner_deleted,
			m.content AS last_message,
			m.created_at AS last_message_at,
			m.product_id AS product_id,
			p.title AS product_title,
			(
				SELECT COUNT(*) FROM messages um
				WHERE um.receiver_id = ? AND um.sender_id = latest.partner_id AND um.is_read = false
			) AS unread_count
		FROM (
			SELECT t.partner_id AS partner_id, MAX(t.id) AS last_id
			FROM (
				SELECT id, CASE WHEN sender_id = ? THEN receiver_id ELSE sender_id END AS partner_id
				FROM messages
				WHERE sender_id = ? OR receiver_id = ?
			) AS t
			GROUP BY t.partner_id
		) AS latest
		JOIN messages m ON m.id = latest.last_id
		JOIN users u ON u.id = latest.partner_id
		LEFT JOIN products p ON p.id = m.product_id
		ORDER BY m.created_at DESC, m.id DESC
	`
	err := d.db.Raw(rawQuery, userID, userID, userID, userID).Scan(&summaries).Error
	if err != nil {
		return nil, err
	}
	return summaries, nil
}

func (d *messageDAO) MarkConversationRead(receiverID, senderID uint) error {
	return d.db.Model(&model.Message{}).
		Where("receiver_id = ? AND sender_id = ? AND is_read = ?", receiverID, senderID, false).
		Update("is_read", true).Error
}

func (d *messageDAO) CountUnread(receiverID uint) (int64, error) {
	var count int64
	err := d.db.Model(&model.Message{}).
		Where("receiver_id = ? AND is_read = ?", receiverID, false).
		Count(&count).Error
	return count, err
}
