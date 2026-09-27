package model

import "time"

// Message はユーザー間のDM。ProductIDは商品に紐づく問い合わせの場合に設定(任意)。
type Message struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	ProductID  *uint     `gorm:"index" json:"product_id,omitempty"`
	SenderID   uint      `gorm:"index;not null" json:"sender_id"`
	Sender     User      `gorm:"foreignKey:SenderID" json:"sender,omitempty"`
	ReceiverID uint      `gorm:"index;not null" json:"receiver_id"`
	Receiver   User      `gorm:"foreignKey:ReceiverID" json:"receiver,omitempty"`
	Content    string    `gorm:"type:text;not null" json:"content"`
	IsRead     bool      `gorm:"default:false" json:"is_read"`
	CreatedAt  time.Time `gorm:"index" json:"created_at"`
}

func (Message) TableName() string { return "messages" }
