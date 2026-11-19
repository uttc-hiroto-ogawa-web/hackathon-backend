package test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"hackathon-backend/ai"
	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/usecase"
	"hackathon-backend/video"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- テスト用のDAO(メモリ上) ----

type fakeVideoDAO struct {
	mu     sync.Mutex
	drafts map[string]*model.VideoDraft
}

func newFakeVideoDAO() *fakeVideoDAO { return &fakeVideoDAO{drafts: map[string]*model.VideoDraft{}} }

func (f *fakeVideoDAO) CreateDraft(d *model.VideoDraft) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, old := range f.drafts {
		if old.UserID == d.UserID {
			delete(f.drafts, id)
		}
	}
	c := *d
	f.drafts[d.ID] = &c
	return nil
}
func (f *fakeVideoDAO) get(id string, userID uint, now time.Time) *model.VideoDraft {
	d, ok := f.drafts[id]
	if !ok || d.UserID != userID || !d.ExpiresAt.After(now) {
		return nil
	}
	return d
}
func (f *fakeVideoDAO) FindDraft(id string, userID uint, now time.Time) (*model.VideoDraft, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d := f.get(id, userID, now); d != nil {
		c := *d
		return &c, nil
	}
	return nil, nil
}
func (f *fakeVideoDAO) DraftExists(id string, userID uint, now time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.get(id, userID, now) != nil, nil
}
func (f *fakeVideoDAO) ReserveAttempt(id string, userID uint, now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.get(id, userID, now)
	if d == nil || d.Attempts >= dao.MaxVideoAttempts {
		return 0, dao.ErrVideoAttemptsExceeded
	}
	d.Attempts++
	return d.Attempts, nil
}
func (f *fakeVideoDAO) ReleaseAttempt(id string, userID uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := f.drafts[id]; ok && d.UserID == userID && d.Attempts > 0 {
		d.Attempts--
	}
	return nil
}
func (f *fakeVideoDAO) SaveDraftClip(id string, userID uint, clip []byte, mime string, startMs, durMs int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := f.drafts[id]; ok && d.UserID == userID {
		d.Data, d.MimeType, d.StartMs, d.DurationMs = clip, mime, startMs, durMs
	}
	return nil
}
func (f *fakeVideoDAO) DeleteDraft(id string, userID uint) error { delete(f.drafts, id); return nil }
func (f *fakeVideoDAO) DeleteExpiredDrafts(now time.Time) error  { return nil }
func (f *fakeVideoDAO) FindProductVideo(uint) (*model.ProductVideo, error) {
	return nil, nil
}

// videoAI は切り出し位置の選択だけを差し替えるAI。
type videoAI struct {
	fakeAIUsecase
	start float64
	err   error
	calls int
}

func (a *videoAI) SelectVideoSegment(ctx context.Context, req usecase.VideoSegmentRequest) (float64, error) {
	a.calls++
	if a.err != nil {
		return 0, a.err
	}
	return a.start, nil
}

// ---- フィクスチャ ----

func testPNG(t *testing.T) *usecase.ImageUpload {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := 0; x < 8; x++ {
		img.Set(x, x, color.RGBA{255, 0, 0, 255})
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return &usecase.ImageUpload{Data: buf.Bytes()}
}

func testVideo(t *testing.T, seconds int) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "in.mp4")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10",
		"-t", strconv.Itoa(seconds), "-pix_fmt", "yuv420p", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg is not available: %v %s", err, b)
	}
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	return data
}

func newVideoUsecase(t *testing.T, a usecase.AIUsecase) (usecase.VideoUsecase, *fakeVideoDAO) {
	t.Helper()
	p, err := video.NewProcessor("ffmpeg", "ffprobe", 2)
	if err != nil {
		t.Skip("ffmpeg/ffprobe is not available")
	}
	d := newFakeVideoDAO()
	return usecase.NewVideoUsecase(p, d, a), d
}

// ---- テスト ----

// 短縮の依頼は「最初の1回 + 追加の2回」までで、4回目は拒否される。元の動画は保存されない。
func TestShortenVideo_AttemptsLimitedToThree(t *testing.T) {
	a := &videoAI{start: 3}
	uc, d := newVideoUsecase(t, a)
	data := testVideo(t, 20)
	in := usecase.ShortenVideoInput{Title: "本棚", Image: testPNG(t), Video: data}

	first, err := uc.ShortenVideo(context.Background(), 1, in)
	require.NoError(t, err)
	assert.Equal(t, 1, first.AttemptsUsed)
	assert.Equal(t, 2, first.AttemptsLeft)
	assert.InDelta(t, 10, first.DurationSec, 0.01)
	assert.InDelta(t, 3, first.StartSec, 0.01)

	in.DraftID = first.DraftID
	second, err := uc.ShortenVideo(context.Background(), 1, in)
	require.NoError(t, err)
	assert.Equal(t, 2, second.AttemptsUsed)
	third, err := uc.ShortenVideo(context.Background(), 1, in)
	require.NoError(t, err)
	assert.Equal(t, 0, third.AttemptsLeft)

	_, err = uc.ShortenVideo(context.Background(), 1, in)
	assert.ErrorIs(t, err, usecase.ErrVideoAttemptsExceeded)
	assert.Equal(t, 3, a.calls, "上限を超えた依頼ではAIを呼ばない")

	// 保存されているのは短縮後の動画だけ(10秒のMP4)
	draft, err := d.FindDraft(first.DraftID, 1, time.Now())
	require.NoError(t, err)
	require.True(t, draft.HasClip())
	assert.Less(t, len(draft.Data), len(data)*4)
}

// 他のユーザーの下書きは使えない・見られない。
func TestShortenVideo_DraftIsPrivate(t *testing.T) {
	uc, _ := newVideoUsecase(t, &videoAI{})
	in := usecase.ShortenVideoInput{Title: "本棚", Image: testPNG(t), Video: testVideo(t, 12)}
	first, err := uc.ShortenVideo(context.Background(), 1, in)
	require.NoError(t, err)

	in.DraftID = first.DraftID
	_, err = uc.ShortenVideo(context.Background(), 2, in)
	assert.ErrorIs(t, err, usecase.ErrVideoDraftNotFound)
	_, err = uc.GetDraftClip(context.Background(), 2, first.DraftID)
	assert.ErrorIs(t, err, usecase.ErrVideoDraftNotFound)
	_, err = uc.GetDraftClip(context.Background(), 1, first.DraftID)
	assert.NoError(t, err)
	_, err = uc.GetDraftClip(context.Background(), 1, "../../etc/passwd")
	assert.ErrorIs(t, err, usecase.ErrVideoDraftNotFound)
}

// 動画として不正な入力は、回数を消費せずに拒否される。
func TestShortenVideo_InvalidInputsDoNotConsumeAttempts(t *testing.T) {
	a := &videoAI{}
	uc, d := newVideoUsecase(t, a)
	png := testPNG(t)

	cases := map[string][]byte{
		"スクリプト":  []byte("#!/bin/sh\nrm -rf /\n"),
		"動画ではない": []byte("hello world, this is not a video at all"),
		"30秒超":   testVideo(t, 35),
	}
	for name, data := range cases {
		_, err := uc.ShortenVideo(context.Background(), 1, usecase.ShortenVideoInput{Title: "本棚", Image: png, Video: data})
		var ve *usecase.ValidationError
		assert.ErrorAs(t, err, &ve, name)
	}
	assert.Equal(t, 0, a.calls)
	assert.Empty(t, d.drafts, "不正な動画では下書きも作らない")

	// 画像なし・禁止語の商品名
	_, err := uc.ShortenVideo(context.Background(), 1, usecase.ShortenVideoInput{Title: "本棚", Video: testVideo(t, 5)})
	assert.Error(t, err)
	_, err = uc.ShortenVideo(context.Background(), 1, usecase.ShortenVideoInput{Title: "覚醒剤", Image: png, Video: testVideo(t, 5)})
	var pe *usecase.ProhibitedError
	assert.ErrorAs(t, err, &pe)
}

// AIが失敗したときは回数を消費しない。禁止と判定されたときは消費する。
func TestShortenVideo_AIFailureRefundsAttempt(t *testing.T) {
	a := &videoAI{err: usecase.ErrVideoAIFailed}
	uc, d := newVideoUsecase(t, a)
	in := usecase.ShortenVideoInput{Title: "本棚", Image: testPNG(t), Video: testVideo(t, 12)}

	_, err := uc.ShortenVideo(context.Background(), 1, in)
	assert.ErrorIs(t, err, usecase.ErrVideoAIFailed)
	for _, draft := range d.drafts {
		assert.Equal(t, 0, draft.Attempts)
	}

	a.err = &usecase.ProhibitedError{Category: "weapons"}
	_, err = uc.ShortenVideo(context.Background(), 1, in)
	var pe *usecase.ProhibitedError
	assert.ErrorAs(t, err, &pe)
}

// AIが「禁止」と答えた動画は拒否され、開始位置が範囲外なら範囲内に丸められる(Geminiをhttptestで模擬)。
func TestSelectVideoSegment_ParsesAIResponse(t *testing.T) {
	respond := func(text string) usecase.AIUsecase {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			payload, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": text}}}}}})
			_, _ = w.Write(payload)
		}))
		t.Cleanup(srv.Close)
		return usecase.NewAIUsecase(ai.NewGeminiClientForTest(srv.Client(), srv.URL))
	}
	req := usecase.VideoSegmentRequest{Title: "本棚", Video: []byte("x"), DurationSec: 25, ClipSec: 10, MaxStartSec: 15}

	start, err := respond(`{"prohibited":false,"category":"none","start_sec":99}`).SelectVideoSegment(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, 15.0, start) // 範囲外は上限に丸める

	start, err = respond(`{"prohibited":false,"category":"none","start_sec":-4}`).SelectVideoSegment(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, 0.0, start)

	_, err = respond(`{"prohibited":true,"category":"drugs","start_sec":1}`).SelectVideoSegment(context.Background(), req)
	var pe *usecase.ProhibitedError
	require.ErrorAs(t, err, &pe)
	assert.Equal(t, "drugs", pe.Category)

	// 形式不正・必須項目の欠落は、通さずに失敗にする(動画内の文字による出力の乗っ取りも、この厳密な解釈で無効化される)
	for _, bad := range []string{`承知しました。0秒からです。`, `{"prohibited":false}`, `{"start_sec":3}`, `{"prohibited":false,"start_sec":"abc"}`} {
		_, err = respond(bad).SelectVideoSegment(context.Background(), req)
		assert.ErrorIs(t, err, usecase.ErrVideoAIFailed, bad)
	}
}
