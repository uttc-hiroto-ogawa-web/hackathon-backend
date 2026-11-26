package usecase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"regexp"
	"strings"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/util"
	"hackathon-backend/video"
)

// MaxVideoBytes は商品動画のアップロードサイズ上限(50MB)。フロントエンドでも検証し、サーバーでも必ず再検証する。
const MaxVideoBytes = video.MaxUploadBytes

// MaxVideoRequestBytes は動画アップロードのリクエスト全体の上限(動画 + 画像 + フォーム項目の余裕)。
const MaxVideoRequestBytes = MaxVideoBytes + MaxImageBytes + (1 << 20)

const (
	videoMime     = "video/mp4"
	draftLifetime = 6 * time.Hour
)

var draftIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ShortenVideoInput は動画短縮の依頼内容。
type ShortenVideoInput struct {
	// DraftID が空なら新しい下書きを作る(最初の依頼)。追加の依頼では、前回返した DraftID を渡す。
	DraftID string
	Title   string
	Image   *ImageUpload // 必須(「AIで商品説明を生成」と同じく、商品画像・商品名・動画がそろって初めて呼べる)
	Video   []byte
}

// ShortenVideoResult は動画短縮の結果。短縮した動画そのものは、下書きに保存される(GetDraftClipで取得)。
type ShortenVideoResult struct {
	DraftID      string  `json:"draft_id"`
	AttemptsUsed int     `json:"attempts_used"`
	AttemptsLeft int     `json:"attempts_left"`
	StartSec     float64 `json:"start_sec"`
	DurationSec  float64 `json:"duration_sec"`
	SizeBytes    int     `json:"size_bytes"`
}

// VideoUsecase は商品動画(AIによる10秒への短縮・保管・配信)を扱う。
type VideoUsecase interface {
	ShortenVideo(ctx context.Context, userID uint, in ShortenVideoInput) (*ShortenVideoResult, error)
	// GetDraftClip は、本人の下書きの短縮動画を返す(出品前のプレビュー用)。
	GetDraftClip(ctx context.Context, userID uint, draftID string) (*model.VideoDraft, error)
	// GetProductVideo は、出品済み商品の短縮動画を返す(商品詳細ページ用)。
	GetProductVideo(ctx context.Context, productID uint) (*model.ProductVideo, error)
}

type videoUsecase struct {
	processor *video.Processor // nilなら動画機能は使えない(ErrVideoUnavailable)
	videoDAO  dao.VideoDAO
	aiUsecase AIUsecase
}

func NewVideoUsecase(processor *video.Processor, videoDAO dao.VideoDAO, aiUsecase AIUsecase) VideoUsecase {
	return &videoUsecase{processor: processor, videoDAO: videoDAO, aiUsecase: aiUsecase}
}

func newDraftID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// videoInputError は動画処理の検証エラーを、利用者向けの入力エラーに変換する。
func videoInputError(err error) error {
	switch {
	case errors.Is(err, video.ErrTooLarge):
		return invalid("video", "動画は50MB以下にしてください。")
	case errors.Is(err, video.ErrTooLong):
		return invalid("video", "動画は30秒以内にしてください。")
	case errors.Is(err, video.ErrUnsupportedFormat):
		return invalid("video", "MP4・MOV・WebM形式の動画を選択してください。")
	case errors.Is(err, video.ErrResolutionTooHigh):
		return invalid("video", "動画の解像度が大きすぎます。フルHD(1920×1080)以下の動画を選択してください。")
	case errors.Is(err, video.ErrUnreadable):
		return invalid("video", "動画を読み取れませんでした。別の動画を選択してください。")
	case errors.Is(err, video.ErrBusy):
		return ErrVideoBusy
	case errors.Is(err, video.ErrToolMissing):
		return ErrVideoUnavailable
	}
	return err
}

func (u *videoUsecase) ShortenVideo(ctx context.Context, userID uint, in ShortenVideoInput) (*ShortenVideoResult, error) {
	if u.processor == nil {
		log.Printf("[video] request rejected: ffmpeg/ffprobe is not installed in this server image")
		return nil, ErrVideoUnavailable
	}
	title := strings.TrimSpace(in.Title)
	if err := validateTitle(title); err != nil {
		return nil, err
	}
	if in.Image == nil {
		return nil, invalid("image", "動画を短縮するには、商品画像を選択してください。")
	}
	imageMime, err := DetectImage(in.Image.Data)
	if err != nil {
		return nil, err
	}
	if len(in.Video) == 0 {
		return nil, invalid("video", "動画を選択してください。")
	}
	if in.DraftID != "" && !draftIDPattern.MatchString(in.DraftID) {
		return nil, invalid("draft_id", "動画の作業IDが不正です。")
	}
	// 明らかな禁止語は、動画を処理する前に拒否する
	if util.ContainsProhibitedKeyword(title) {
		return nil, &ProhibitedError{Category: "other_illegal"}
	}

	// 1) 動画の検証(形式・サイズ・長さ・解像度)。ここで失敗したものは、依頼の回数を消費しない。
	src, err := u.processor.Open(ctx, in.Video)
	if err != nil {
		return nil, videoInputError(err)
	}
	defer src.Close() // 元の動画は、成功しても失敗しても、この関数を出る時に必ず削除される

	now := time.Now()
	_ = u.videoDAO.DeleteExpiredDrafts(now) // 期限切れの下書きの掃除(失敗しても処理は続ける)

	// 2) 下書きの用意と、依頼回数の予約(最初の1回 + 追加の2回まで。サーバー側で数える)
	draftID := in.DraftID
	if draftID == "" {
		if draftID, err = newDraftID(); err != nil {
			return nil, err
		}
		if err := u.videoDAO.CreateDraft(&model.VideoDraft{ID: draftID, UserID: userID, ExpiresAt: now.Add(draftLifetime)}); err != nil {
			return nil, err
		}
	} else {
		exists, err := u.videoDAO.DraftExists(draftID, userID, now)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrVideoDraftNotFound
		}
	}
	used, err := u.videoDAO.ReserveAttempt(draftID, userID, now)
	if err != nil {
		if errors.Is(err, dao.ErrVideoAttemptsExceeded) {
			return nil, ErrVideoAttemptsExceeded
		}
		return nil, err
	}
	// AI・変換の側の都合で失敗したときは、利用者の回数を消費しない
	release := func() {
		if err := u.videoDAO.ReleaseAttempt(draftID, userID); err != nil {
			log.Printf("[video] could not release attempt: %v", err)
		}
	}

	// 3) AIに見せる軽量コピー(低解像度・音声なし)を作り、AIに切り出し位置の選択と内容の審査をさせる
	analysisCopy, err := src.AnalysisCopy(ctx)
	if err != nil {
		release()
		return nil, videoInputError(err)
	}
	start, err := u.aiUsecase.SelectVideoSegment(ctx, VideoSegmentRequest{
		Title:       title,
		Image:       &ai.ImageInput{Data: in.Image.Data, MimeType: imageMime},
		Video:       analysisCopy,
		DurationSec: src.Info.DurationSec,
		ClipSec:     src.ClipLength(),
		MaxStartSec: src.MaxStart(),
	})
	if err != nil {
		var pe *ProhibitedError
		if !errors.As(err, &pe) { // 禁止と判定された場合は、依頼として数える
			release()
		}
		return nil, err
	}

	// 4) 元の動画から、指定位置の10秒を切り出す(切り出し以外の加工はしない)
	clip, err := src.Clip(ctx, start)
	if err != nil {
		release()
		return nil, videoInputError(err)
	}
	durationSec := src.ClipLength()
	if err := u.videoDAO.SaveDraftClip(draftID, userID, clip, videoMime, int(start*1000), int(durationSec*1000)); err != nil {
		release()
		return nil, err
	}

	return &ShortenVideoResult{
		DraftID:      draftID,
		AttemptsUsed: used,
		AttemptsLeft: dao.MaxVideoAttempts - used,
		StartSec:     start,
		DurationSec:  durationSec,
		SizeBytes:    len(clip),
	}, nil
}

func (u *videoUsecase) GetDraftClip(_ context.Context, userID uint, draftID string) (*model.VideoDraft, error) {
	if !draftIDPattern.MatchString(draftID) {
		return nil, ErrVideoDraftNotFound
	}
	draft, err := u.videoDAO.FindDraft(draftID, userID, time.Now())
	if err != nil {
		return nil, err
	}
	if draft == nil || !draft.HasClip() {
		return nil, ErrVideoDraftNotFound
	}
	return draft, nil
}

func (u *videoUsecase) GetProductVideo(_ context.Context, productID uint) (*model.ProductVideo, error) {
	v, err := u.videoDAO.FindProductVideo(productID)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, ErrVideoNotFound
	}
	return v, nil
}
