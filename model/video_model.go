package model

import "time"

// ProductVideo は商品に紐づく、AIで10秒に短縮した動画。DBに永続保存するのはこの短縮後の動画だけで、
// ユーザーがアップロードした元の動画は保存しない(処理後・出品時に破棄)。
// 配信は GET /api/products/:id/video(商品詳細ページだけが読み込む)。
type ProductVideo struct {
	ID         uint      `gorm:"primaryKey" json:"-"`
	ProductID  uint      `gorm:"uniqueIndex;not null" json:"-"`
	MimeType   string    `gorm:"size:50;not null" json:"-"`
	DurationMs int       `gorm:"not null" json:"-"`
	SizeBytes  int       `gorm:"not null" json:"-"`
	Data       []byte    `gorm:"type:longblob;not null" json:"-"`
	CreatedAt  time.Time `json:"-"`
}

func (ProductVideo) TableName() string { return "product_videos" }

// VideoDraft は、出品フォームで作成中の「短縮した動画」の一時保存。
//   - 出品するまでの間、短縮結果を預かる(出品時に ProductVideo へ移し、この行は削除する)。
//   - Attempts は、このフォームで行ったAIへの短縮依頼の回数(最初の1回 + 追加2回 = 最大3回)をサーバー側で数える。
//   - 元の動画は保存しない。ExpiresAt を過ぎた下書きは削除する。
type VideoDraft struct {
	ID         string    `gorm:"primaryKey;size:36" json:"-"`
	UserID     uint      `gorm:"index;not null" json:"-"`
	Attempts   int       `gorm:"not null;default:0" json:"-"`
	StartMs    int       `gorm:"not null;default:0" json:"-"`
	DurationMs int       `gorm:"not null;default:0" json:"-"`
	MimeType   string    `gorm:"size:50;not null;default:''" json:"-"`
	Data       []byte    `gorm:"type:longblob" json:"-"`
	CreatedAt  time.Time `json:"-"`
	UpdatedAt  time.Time `json:"-"`
	ExpiresAt  time.Time `gorm:"index;not null" json:"-"`
}

func (VideoDraft) TableName() string { return "video_drafts" }

// HasClip は短縮結果が保存済みか。
func (d VideoDraft) HasClip() bool { return len(d.Data) > 0 }
