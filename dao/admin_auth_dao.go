package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// AdminAuthDAO は、管理画面のメールコード認証とセッションの保存。
type AdminAuthDAO interface {
	// CreateChallenge は新しいコードを保存する。同じユーザーの未使用のコードは、無効にする(常に最新の1つだけが有効)。
	CreateChallenge(c *model.AdminMFAChallenge) error
	LastChallengeAt(userID uint) (*time.Time, error)
	CountChallengesSince(userID uint, since time.Time) (int64, error)
	// LatestOpenChallenge は、未使用で期限内の最新のコード。無ければ nil。
	LatestOpenChallenge(userID uint, now time.Time) (*model.AdminMFAChallenge, error)
	// TryAttempt は試行回数を1増やす。すでに max 回に達している・使用済みなら false(これ以上試せない)。
	TryAttempt(id uint64, max int) (bool, error)
	// Consume はコードを使用済みにする。すでに使用済みなら false(二重に使わせない)。
	Consume(id uint64) (bool, error)

	CreateSession(s *model.AdminSession) error
	FindSession(tokenHash string) (*model.AdminSession, error)
	TouchSession(id uint64, now time.Time) error
	RevokeSession(id uint64, now time.Time) error
	RevokeUserSessions(userID uint, now time.Time) error
	// ConsumeReauth は、再ログインの認証時刻(authTime)を「使用済み」にする。
	// すでにこの時刻以降のものが使われていたら false(同じ再ログインを、2つ目の操作に使わせない)。
	ConsumeReauth(tokenHash string, userID uint, authTime int64) (bool, error)
	// PurgeOld は、期限切れ・失効・使用済みの古いものを削除する。
	PurgeOld(before time.Time) (int64, error)
}

type adminAuthDAO struct{ db *gorm.DB }

func NewAdminAuthDAO(db *gorm.DB) AdminAuthDAO { return &adminAuthDAO{db: db} }

func (d *adminAuthDAO) CreateChallenge(c *model.AdminMFAChallenge) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE admin_mfa_challenges SET consumed_at = NOW(6) WHERE user_id = ? AND consumed_at IS NULL`, c.UserID).Error; err != nil {
			return err
		}
		return tx.Create(c).Error
	})
}

func (d *adminAuthDAO) LastChallengeAt(userID uint) (*time.Time, error) {
	var row model.AdminMFAChallenge
	err := d.db.Where("user_id = ?", userID).Order("id DESC").Limit(1).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.CreatedAt, nil
}

func (d *adminAuthDAO) CountChallengesSince(userID uint, since time.Time) (int64, error) {
	var n int64
	err := d.db.Model(&model.AdminMFAChallenge{}).Where("user_id = ? AND created_at >= ?", userID, since).Count(&n).Error
	return n, err
}

func (d *adminAuthDAO) LatestOpenChallenge(userID uint, now time.Time) (*model.AdminMFAChallenge, error) {
	var row model.AdminMFAChallenge
	err := d.db.Where("user_id = ? AND consumed_at IS NULL AND expires_at > ?", userID, now).
		Order("id DESC").Limit(1).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (d *adminAuthDAO) TryAttempt(id uint64, max int) (bool, error) {
	res := d.db.Exec(`UPDATE admin_mfa_challenges SET attempts = attempts + 1
		WHERE id = ? AND consumed_at IS NULL AND attempts < ?`, id, max)
	return res.RowsAffected == 1, res.Error
}

func (d *adminAuthDAO) Consume(id uint64) (bool, error) {
	res := d.db.Exec(`UPDATE admin_mfa_challenges SET consumed_at = NOW(6) WHERE id = ? AND consumed_at IS NULL`, id)
	return res.RowsAffected == 1, res.Error
}

func (d *adminAuthDAO) CreateSession(s *model.AdminSession) error { return d.db.Create(s).Error }

func (d *adminAuthDAO) FindSession(tokenHash string) (*model.AdminSession, error) {
	var row model.AdminSession
	err := d.db.Where("token_hash = ?", tokenHash).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (d *adminAuthDAO) TouchSession(id uint64, now time.Time) error {
	return d.db.Exec(`UPDATE admin_sessions SET last_seen_at = ? WHERE id = ?`, now, id).Error
}

func (d *adminAuthDAO) RevokeSession(id uint64, now time.Time) error {
	return d.db.Exec(`UPDATE admin_sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id).Error
}

func (d *adminAuthDAO) RevokeUserSessions(userID uint, now time.Time) error {
	return d.db.Exec(`UPDATE admin_sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, now, userID).Error
}

func (d *adminAuthDAO) ConsumeReauth(tokenHash string, userID uint, authTime int64) (bool, error) {
	res := d.db.Exec(`UPDATE admin_sessions SET reauth_auth_time = ?
		WHERE token_hash = ? AND user_id = ? AND revoked_at IS NULL AND reauth_auth_time < ?`,
		authTime, tokenHash, userID, authTime)
	return res.RowsAffected == 1, res.Error
}

func (d *adminAuthDAO) PurgeOld(before time.Time) (int64, error) {
	r1 := d.db.Exec(`DELETE FROM admin_mfa_challenges WHERE created_at < ?`, before)
	if r1.Error != nil {
		return 0, r1.Error
	}
	r2 := d.db.Exec(`DELETE FROM admin_sessions WHERE expires_at < ? OR (revoked_at IS NOT NULL AND revoked_at < ?)`, before, before)
	return r1.RowsAffected + r2.RowsAffected, r2.Error
}
