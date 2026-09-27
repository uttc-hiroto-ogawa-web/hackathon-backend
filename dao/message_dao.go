package dao

import (
	"flea-market-app/backend/model"

	"gorm.io/gorm"
)

type MessageDAO interface {
	Create(message *model.Message) error
	FindConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error)
	// ListConversationPartners はログインユーザーがやり取りしたことのある相手一覧(最新メッセージ付き)を返す。
	ListConversationPartners(userID uint) ([]ConversationSummary, error)
	MarkConversationRead(receiverID, senderID uint) error
	CountUnread(receiverID uint) (int64, error)
}

// ConversationSummary はDM一覧画面用の要約情報。
type ConversationSummary struct {
	PartnerID      uint   `json:"partner_id"`
	PartnerName    string `json:"partner_name"`
	LastMessage    string `json:"last_message"`
	LastMessageAt  string `json:"last_message_at"`
	UnreadCount    int64  `json:"unread_count"`
}

type messageDAO struct {
	db *gorm.DB
}

func NewMessageDAO(db *gorm.DB) MessageDAO {
	return &messageDAO{db: db}
}

func (d *messageDAO) Create(message *model.Message) error {
	return d.db.Create(message).Error
}

// FindConversation は2ユーザー間のメッセージ履歴を時系列で取得する。
func (d *messageDAO) FindConversation(userA, userB uint, page, limit int) ([]model.Message, int64, error) {
	query := d.db.Model(&model.Message{}).Where(
		"(sender_id = ? AND receiver_id = ?) OR (sender_id = ? AND receiver_id = ?)",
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

	var messages []model.Message
	err := query.Order("created_at ASC").Limit(limit).Offset(offset).Find(&messages).Error
	if err != nil {
		return nil, 0, err
	}
	return messages, total, nil
}

func (d *messageDAO) ListConversationPartners(userID uint) ([]ConversationSummary, error) {
	var summaries []ConversationSummary

	// 送受信両方向から関わりのある相手IDのうち、直近のメッセージを集約する。
	rawQuery := `
		SELECT
			partner_id,
			u.name AS partner_name,
			m.content AS last_message,
			m.created_at AS last_message_at,
			(
				SELECT COUNT(*) FROM messages um
				WHERE um.receiver_id = ? AND um.sender_id = partner_id AND um.is_read = false
			) AS unread_count
		FROM (
			SELECT
				CASE WHEN sender_id = ? THEN receiver_id ELSE sender_id END AS partner_id,
				MAX(created_at) AS max_created_at
			FROM messages
			WHERE sender_id = ? OR receiver_id = ?
			GROUP BY partner_id
		) AS latest
		JOIN messages m ON (
			(m.sender_id = latest.partner_id AND m.receiver_id = ?) OR
			(m.receiver_id = latest.partner_id AND m.sender_id = ?)
		) AND m.created_at = latest.max_created_at
		JOIN users u ON u.id = latest.partner_id
		ORDER BY m.created_at DESC
	`
	err := d.db.Raw(rawQuery, userID, userID, userID, userID, userID, userID).Scan(&summaries).Error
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
