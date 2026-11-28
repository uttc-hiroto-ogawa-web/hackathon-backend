package dao

import (
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// MaxEmailAttempts は、1通のメールを送り直す回数の上限(超えたら failed のままにする)。
const MaxEmailAttempts = 5

// OutboxStats は送信待ちメールの件数。
type OutboxStats struct {
	Pending int64 `json:"pending"`
	Failed  int64 `json:"failed"`
}

type OutboxDAO interface {
	Enqueue(rows []model.EmailOutbox) error
	// Claim は、送信待ちを最大 limit 件、この token のものとして確保して返す(複数インスタンスで同じメールを二重に送らない)。
	Claim(token string, limit int) ([]model.EmailOutbox, error)
	// MarkSent は送信済みにする。本文(再設定のリンクなど)はここで消す。
	MarkSent(id uint64) error
	// MarkFailed は失敗を記録し、回数の上限までは送信待ちに戻す。
	MarkFailed(id uint64, reason string) error
	// ReleaseStale は、確保したまま長く止まっているもの(処理中にインスタンスが止まった等)を送信待ちに戻す。
	ReleaseStale(olderThan time.Time) error
	// PurgeOld は、古い送信済み・失敗のメールを削除する(メールアドレスを長く残さない)。
	PurgeOld(before time.Time) (int64, error)
	Stats() (OutboxStats, error)
}

type outboxDAO struct{ db *gorm.DB }

func NewOutboxDAO(db *gorm.DB) OutboxDAO { return &outboxDAO{db: db} }

func (d *outboxDAO) Enqueue(rows []model.EmailOutbox) error {
	if len(rows) == 0 {
		return nil
	}
	return d.db.CreateInBatches(&rows, 200).Error
}

func (d *outboxDAO) Claim(token string, limit int) ([]model.EmailOutbox, error) {
	res := d.db.Exec(`
		UPDATE email_outbox SET status = ?, claim_token = ?, claimed_at = NOW(6)
		WHERE status = ? ORDER BY id ASC LIMIT ?`,
		model.EmailSending, token, model.EmailPending, limit)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil, res.Error
	}
	var rows []model.EmailOutbox
	err := d.db.Where("claim_token = ? AND status = ?", token, model.EmailSending).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (d *outboxDAO) MarkSent(id uint64) error {
	return d.db.Exec(`UPDATE email_outbox SET status = ?, body = '', last_error = NULL, claim_token = NULL, sent_at = NOW(6) WHERE id = ?`,
		model.EmailSent, id).Error
}

func (d *outboxDAO) MarkFailed(id uint64, reason string) error {
	if len(reason) > 250 {
		reason = reason[:250]
	}
	return d.db.Exec(`
		UPDATE email_outbox
		SET attempts = attempts + 1, last_error = ?, claim_token = NULL,
		    body = IF(attempts + 1 >= ? AND kind = 'admin_mfa', '', body),
		    status = IF(attempts + 1 >= ?, ?, ?)
		WHERE id = ?`, reason, MaxEmailAttempts, MaxEmailAttempts, model.EmailFailed, model.EmailPending, id).Error
}

func (d *outboxDAO) ReleaseStale(olderThan time.Time) error {
	return d.db.Exec(`UPDATE email_outbox SET status = ?, claim_token = NULL WHERE status = ? AND claimed_at < ?`,
		model.EmailPending, model.EmailSending, olderThan).Error
}

func (d *outboxDAO) PurgeOld(before time.Time) (int64, error) {
	res := d.db.Where("status IN ? AND created_at < ?", []string{model.EmailSent, model.EmailFailed}, before).
		Delete(&model.EmailOutbox{})
	return res.RowsAffected, res.Error
}

func (d *outboxDAO) Stats() (OutboxStats, error) {
	var st OutboxStats
	err := d.db.Raw(`SELECT
		(SELECT COUNT(*) FROM email_outbox WHERE status IN ('pending','sending')) AS pending,
		(SELECT COUNT(*) FROM email_outbox WHERE status = 'failed') AS failed`).Scan(&st).Error
	return st, err
}
