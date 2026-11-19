package video

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func newTestProcessor(t *testing.T) *Processor {
	t.Helper()
	p, err := NewProcessor("ffmpeg", "ffprobe", 2)
	if err != nil {
		t.Skip("ffmpeg/ffprobe is not available")
	}
	return p
}

// makeVideo はテスト用の動画(testsrc)を生成する。
func makeVideo(t *testing.T, seconds int, size string, ext string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "in."+ext)
	args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc=size=" + size + ":rate=10", "-t", strconv.Itoa(seconds), "-pix_fmt", "yuv420p"}
	if ext == "webm" {
		args = append(args, "-c:v", "libvpx", "-b:v", "200k")
	}
	args = append(args, out)
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Skipf("cannot generate test video: %v %s", err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSniff(t *testing.T) {
	if _, err := Sniff([]byte("#!/bin/sh\nrm -rf /\n")); err == nil {
		t.Error("script must be rejected")
	}
	if _, err := Sniff([]byte("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:0\nfile:///etc/passwd")); err == nil {
		t.Error("HLS playlist must be rejected")
	}
	if _, err := Sniff([]byte("MZ\x90\x00\x03\x00\x00\x00\x04\x00\x00\x00")); err == nil {
		t.Error("executable must be rejected")
	}
	if c, err := Sniff(append([]byte{0, 0, 0, 0x20}, []byte("ftypisom\x00\x00\x02\x00")...)); err != nil || c != ContainerMOV {
		t.Errorf("mp4: %v %v", c, err)
	}
	if c, err := Sniff([]byte{0x1A, 0x45, 0xDF, 0xA3, 0x01}); err != nil || c != ContainerWebM {
		t.Errorf("webm: %v %v", c, err)
	}
}

func TestOpenRejectsFakeVideo(t *testing.T) {
	p := newTestProcessor(t)
	if _, err := p.Open(context.Background(), []byte("これは動画ではありません")); err == nil {
		t.Fatal("fake video must be rejected")
	}
	// ftypだけ偽装した中身(ffprobeで読めない)も拒否される
	fake := append([]byte{0, 0, 0, 0x20}, []byte("ftypisom garbage garbage garbage")...)
	if _, err := p.Open(context.Background(), fake); err == nil {
		t.Fatal("garbage with ftyp must be rejected")
	}
}

func TestOpenRejectsTooLong(t *testing.T) {
	p := newTestProcessor(t)
	data := makeVideo(t, 35, "160x120", "mp4")
	if _, err := p.Open(context.Background(), data); err != ErrTooLong {
		t.Fatalf("want ErrTooLong, got %v", err)
	}
}

func TestOpenRejectsTooLarge(t *testing.T) {
	p := newTestProcessor(t)
	if _, err := p.Open(context.Background(), make([]byte, MaxUploadBytes+1)); err != ErrTooLarge {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestClipIs10SecondsAndAnalysisCopyWorks(t *testing.T) {
	p := newTestProcessor(t)
	data := makeVideo(t, 25, "320x240", "mp4")
	src, err := p.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if src.MaxStart() < 14 || src.MaxStart() > 15.5 {
		t.Errorf("MaxStart=%v", src.MaxStart())
	}
	proxy, err := src.AnalysisCopy(context.Background())
	if err != nil || len(proxy) == 0 {
		t.Fatalf("analysis copy: %v", err)
	}
	// 範囲外の開始位置は丸められる
	clip, err := src.Clip(context.Background(), 9999)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := Sniff(clip); c != ContainerMOV {
		t.Error("clip must be mp4")
	}
	// 出力の長さ・音声なしを確認
	f := filepath.Join(t.TempDir(), "clip.mp4")
	_ = os.WriteFile(f, clip, 0o600)
	info, err := p.probe(context.Background(), filepath.Dir(f), f, ContainerMOV)
	if err != nil || info.DurationSec < 9 || info.DurationSec > 10.5 {
		t.Fatalf("clip info: %+v %v", info, err)
	}
	if info.Width != 320 || info.Height != 240 {
		t.Errorf("size must not change: %dx%d", info.Width, info.Height)
	}
}

func TestShortVideoIsKeptWhole(t *testing.T) {
	p := newTestProcessor(t)
	data := makeVideo(t, 5, "320x240", "webm")
	src, err := p.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if src.ClipLength() > 5.5 || src.MaxStart() != 0 {
		t.Errorf("len=%v maxStart=%v", src.ClipLength(), src.MaxStart())
	}
	if _, err := src.Clip(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
}

func TestTempFilesAreRemoved(t *testing.T) {
	p := newTestProcessor(t)
	data := makeVideo(t, 3, "160x120", "mp4")
	src, err := p.Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	dir := src.dir
	src.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("temp dir must be removed")
	}
	src.Close() // 二重Closeしても問題ない
}

func TestBusyWhenSlotsAreFull(t *testing.T) {
	p := newTestProcessor(t)
	data := makeVideo(t, 3, "160x120", "mp4")
	a, _ := p.Open(context.Background(), data)
	b, _ := p.Open(context.Background(), data)
	defer a.Close()
	defer b.Close()
	if _, err := p.Open(context.Background(), data); err != ErrBusy {
		t.Fatalf("want ErrBusy, got %v", err)
	}
}
