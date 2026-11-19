package dao

import (
	"errors"
	"time"

	"hackathon-backend/model"

	"gorm.io/gorm"
)

// MaxVideoAttempts はAIへの短縮依頼の上限(最初の1回 + 追加2回)。
const MaxVideoAttempts = 3

var ErrVideoAttemptsExceeded = errors.New("video: attempts exceeded")

type VideoDAO interface {
	// CreateDraft は新しい下書きを作る。同じユーザーの古い下書きは削除する(DBに動画を溜め込ませない)。
	CreateDraft(draft *model.VideoDraft) error
	// FindDraft は、本人の有効期限内の下書きを(動画の実体も含めて)返す(無ければ nil)。
	FindDraft(id string, userID uint, now time.Time) (*model.VideoDraft, error)
	// DraftExists は、本人の有効期限内の下書きがあるか(動画の実体は読み込まない)。
	DraftExists(id string, userID uint, now time.Time) (bool, error)
	// ReserveAttempt は依頼回数を1つ増やす。上限に達していれば ErrVideoAttemptsExceeded。
	// 「回数が上限未満」の判定と加算を1つのUPDATEで行うので、同時に連打しても上限を超えない。加算後の回数を返す。
	ReserveAttempt(id string, userID uint, now time.Time) (int, error)
	// ReleaseAttempt は、AIの処理が失敗した(利用者の責任でない)ときに、予約した回数を戻す。
	ReleaseAttempt(id string, userID uint) error
	SaveDraftClip(id string, userID uint, clip []byte, mimeType string, startMs, durationMs int) error
	DeleteDraft(id string, userID uint) error
	DeleteExpiredDrafts(now time.Time) error
	FindProductVideo(productID uint) (*model.ProductVideo, error)
}

type videoDAO struct{ db *gorm.DB }

func NewVideoDAO(db *gorm.DB) VideoDAO { return &videoDAO{db: db} }

func (d *videoDAO) CreateDraft(draft *model.VideoDraft) error {
	return d.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", draft.UserID).Delete(&model.VideoDraft{}).Error; err != nil {
			return err
		}
		return tx.Create(draft).Error
	})
}

func (d *videoDAO) FindDraft(id string, userID uint, now time.Time) (*model.VideoDraft, error) {
	var draft model.VideoDraft
	err := d.db.Where("id = ? AND user_id = ? AND expires_at > ?", id, userID, now).First(&draft).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &draft, nil
}

func (d *videoDAO) DraftExists(id string, userID uint, now time.Time) (bool, error) {
	var n int64
	err := d.db.Model(&model.VideoDraft{}).
		Where("id = ? AND user_id = ? AND expires_at > ?", id, userID, now).Count(&n).Error
	return n > 0, err
}

func (d *videoDAO) ReserveAttempt(id string, userID uint, now time.Time) (int, error) {
	res := d.db.Model(&model.VideoDraft{}).
		Where("id = ? AND user_id = ? AND expires_at > ? AND attempts < ?", id, userID, now, MaxVideoAttempts).
		UpdateColumn("attempts", gorm.Expr("attempts + 1"))
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, ErrVideoAttemptsExceeded
	}
	var attempts int
	if err := d.db.Model(&model.VideoDraft{}).Select("attempts").Where("id = ?", id).Scan(&attempts).Error; err != nil {
		return 0, err
	}
	return attempts, nil
}

func (d *videoDAO) ReleaseAttempt(id string, userID uint) error {
	return d.db.Model(&model.VideoDraft{}).
		Where("id = ? AND user_id = ? AND attempts > 0", id, userID).
		UpdateColumn("attempts", gorm.Expr("attempts - 1")).Error
}

func (d *videoDAO) SaveDraftClip(id string, userID uint, clip []byte, mimeType string, startMs, durationMs int) error {
	return d.db.Model(&model.VideoDraft{}).Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]interface{}{"data": clip, "mime_type": mimeType, "start_ms": startMs, "duration_ms": durationMs}).Error
}

func (d *videoDAO) DeleteDraft(id string, userID uint) error {
	return d.db.Where("id = ? AND user_id = ?", id, userID).Delete(&model.VideoDraft{}).Error
}

func (d *videoDAO) DeleteExpiredDrafts(now time.Time) error {
	return d.db.Where("expires_at <= ?", now).Delete(&model.VideoDraft{}).Error
}

func (d *videoDAO) FindProductVideo(productID uint) (*model.ProductVideo, error) {
	var v model.ProductVideo
	err := d.db.Where("product_id = ?", productID).First(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}
