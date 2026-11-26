// Package video は、出品時にアップロードされる商品動画の検証・解析・切り出しを行う。
//
// アップロードされる動画は「信頼できない入力」として扱う。想定する攻撃と対策:
//   - 動画に偽装したプログラム・スクリプト・HLSの再生リスト等: 先頭バイト(マジックナンバー)でMP4/MOV/WebMだけを通し、
//     ffmpegには入力形式(demuxer)を明示して「形式の自動判定」をさせない。プロトコルは file のみ許可する(外部URL・他のファイルの読み出しを禁止)。
//   - ファイル名によるコマンド実行・パス操作: クライアントのファイル名は一切使わない。作業用の一時ディレクトリ(0700)の中の、
//     固定の名前のファイルだけを使う。外部プログラムは、シェルを介さず、引数を配列で渡して実行する。
//   - 巨大・長大な動画による資源枯渇: サイズ・長さ・解像度の上限、同時実行数の上限、実行時間の上限、出力サイズの上限。
//   - 元動画に仕込まれた中身: 配信するのは、こちらで作り直した動画(再エンコード)だけ。元のコンテナ・メタデータ・音声・字幕・添付データは引き継がない。
//   - 元動画の保存: 元動画は一時ディレクトリにだけ置き、処理が終わったら(エラー時も)必ず削除する。DBには保存しない。
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxUploadBytes はアップロードできる動画のサイズ上限。
	MaxUploadBytes = 50 << 20
	// MaxSourceSeconds はアップロードできる動画の長さの上限(秒)。コンテナの時刻の丸め誤差を見込んで少しだけ許容する。
	MaxSourceSeconds = 30
	sourceSlack      = 0.3
	// ClipSeconds は短縮後の長さ(秒)。
	ClipSeconds = 10
	// MaxClipBytes は短縮後の動画のサイズ上限(DBのパケット上限・メモリを守る)。
	MaxClipBytes = 32 << 20

	// 解像度の上限(フルHD = 1920x1080、縦向きの1080x1920も同じ)。
	// 実測で、最終クリップの再エンコード(x264)のメモリは 720p≒170MB / 1080p≒300MB / 4K≒950MB。
	// 4Kまで受けると大きなメモリ(=費用)が必要になるため、フルHDまでに限る。
	maxPixels = 1920 * 1088
	maxDim    = 2160
)

var (
	ErrUnsupportedFormat = errors.New("video: unsupported format")
	ErrTooLarge          = errors.New("video: too large")
	ErrTooLong           = errors.New("video: too long")
	ErrUnreadable        = errors.New("video: unreadable")
	ErrResolutionTooHigh = errors.New("video: resolution too high")
	// ErrBusy は、同時に処理できる動画の数の上限に達していること。
	ErrBusy = errors.New("video: busy")
	// ErrToolMissing は ffmpeg / ffprobe が使えないこと。
	ErrToolMissing = errors.New("video: ffmpeg is not available")
)

// Container はffmpegへ明示する入力形式(demuxer)。
type Container string

const (
	ContainerMOV  Container = "mov,mp4,m4a,3gp,3g2,mj2" // MP4 / MOV
	ContainerWebM Container = "matroska,webm"
)

// Sniff は先頭バイトから動画の形式を判定する。拡張子・Content-Type・ファイル名は信用しない。
func Sniff(data []byte) (Container, error) {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return ContainerMOV, nil
	}
	if len(data) >= 4 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3 {
		return ContainerWebM, nil
	}
	return "", ErrUnsupportedFormat
}

// Info は動画の基本情報。
type Info struct {
	DurationSec float64
	Width       int
	Height      int
}

// Processor は ffmpeg / ffprobe を安全に実行する。
type Processor struct {
	ffmpeg  string
	ffprobe string
	timeout time.Duration
	slots   chan struct{}
}

// NewProcessor は実行ファイルのパス(PATHからの検索を含む)を解決する。見つからなければ ErrToolMissing を含むエラー。
// maxConcurrent は同時に処理できる動画の数。
func NewProcessor(ffmpegPath, ffprobePath string, maxConcurrent int) (*Processor, error) {
	ff, err := lookTool(ffmpegPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrToolMissing, err)
	}
	fp, err := lookTool(ffprobePath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrToolMissing, err)
	}
	if maxConcurrent < 1 {
		maxConcurrent = 2
	}
	return &Processor{ffmpeg: ff, ffprobe: fp, timeout: 90 * time.Second, slots: make(chan struct{}, maxConcurrent)}, nil
}

// lookTool は実行ファイルを探す。指定(PATH上の名前または絶対パス)で見つからなければ、
// コンテナで実行ファイルを置く典型的な場所も探す(PATH環境変数が想定と違う環境でも見つけられるように)。
func lookTool(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}
	if strings.ContainsRune(name, '/') {
		return "", err // 絶対パスの指定は、その場所だけを見る
	}
	for _, dir := range []string{"/usr/local/bin", "/usr/bin", "/bin"} {
		if p, e := exec.LookPath(dir + "/" + name); e == nil {
			return p, nil
		}
	}
	return "", err
}

// Path は解決された ffmpeg / ffprobe のパス(起動時のログ用)。
func (p *Processor) Path() (ffmpeg, ffprobe string) { return p.ffmpeg, p.ffprobe }

// Source は検証済みの、アップロードされた元動画。作業用の一時ディレクトリを持つため、必ず Close すること。
type Source struct {
	p         *Processor
	dir       string
	path      string
	container Container
	Info      Info
	closed    bool
}

// Open は動画を検証し、一時ディレクトリに置いて解析する。呼び出し側は、成功したら必ず Close を呼ぶ。
// 失敗時は内部で後片付けをするので、Close は不要。
func (p *Processor) Open(ctx context.Context, data []byte) (*Source, error) {
	if len(data) > MaxUploadBytes {
		return nil, ErrTooLarge
	}
	container, err := Sniff(data)
	if err != nil {
		return nil, err
	}
	select {
	case p.slots <- struct{}{}:
	default:
		return nil, ErrBusy
	}
	dir, err := os.MkdirTemp("", "videojob-*")
	if err != nil {
		<-p.slots
		return nil, err
	}
	s := &Source{p: p, dir: dir, path: filepath.Join(dir, "source.bin"), container: container}
	fail := func(err error) (*Source, error) {
		s.Close()
		return nil, err
	}
	if err := os.WriteFile(s.path, data, 0o600); err != nil {
		return fail(err)
	}
	info, err := p.probe(ctx, s.dir, s.path, container)
	if err != nil {
		return fail(err)
	}
	if info.DurationSec > MaxSourceSeconds+sourceSlack {
		return fail(ErrTooLong)
	}
	if info.Width <= 0 || info.Height <= 0 || info.Width > maxDim || info.Height > maxDim || info.Width*info.Height > maxPixels {
		return fail(ErrResolutionTooHigh)
	}
	s.Info = info
	return s, nil
}

// Close は一時ファイルを削除し、同時実行の枠を返す。何度呼んでもよい。
func (s *Source) Close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	_ = os.RemoveAll(s.dir)
	<-s.p.slots
}

// ClipLength は、この動画から切り出す長さ(秒)。元が短ければ、動画全体。
func (s *Source) ClipLength() float64 {
	return math.Min(ClipSeconds, s.Info.DurationSec)
}

// MaxStart は、切り出しの開始位置として指定できる最大値(秒)。
func (s *Source) MaxStart() float64 {
	return math.Max(0, s.Info.DurationSec-ClipSeconds)
}

// AnalysisCopy は、AIに見せるための軽量なコピー(低解像度・低フレームレート・音声なし)を作る。
// 音声を渡さないのは、音声に紛れた指示(プロンプトインジェクション)をAIに届けないため。
func (s *Source) AnalysisCopy(ctx context.Context) ([]byte, error) {
	out := filepath.Join(s.dir, "analysis.mp4")
	args := append(s.inputArgs(),
		"-map", "0:v:0", "-an", "-sn", "-dn", "-map_metadata", "-1",
		"-vf", "scale=-2:360,fps=2",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "34", "-pix_fmt", "yuv420p",
		"-t", strconv.Itoa(MaxSourceSeconds+1),
		"-fs", "15000000", "-f", "mp4", out)
	if err := s.p.runFFmpeg(ctx, s.dir, args); err != nil {
		return nil, err
	}
	return readLimited(out, 15_000_000)
}

// Clip は start 秒から ClipLength 秒を切り出す(切り出し以外の加工はしない)。
//   - フレーム単位で正確に切るため、再エンコード(画質は元に近い設定)をする。明るさ・色・大きさ・形・速度は変えない
//     (H.264が要求する「幅・高さが偶数」に満たない場合の1ピクセルの切り捨てだけ、やむを得ず行う)。
//   - 音声・字幕・メタデータは引き継がない(AIが確認できない音声を、公開する動画に残さない)。
//   - start は MaxStart の範囲に収める(範囲外の指定は丸める)。
func (s *Source) Clip(ctx context.Context, start float64) ([]byte, error) {
	if math.IsNaN(start) || math.IsInf(start, 0) || start < 0 {
		start = 0
	}
	if start > s.MaxStart() {
		start = s.MaxStart()
	}
	out := filepath.Join(s.dir, "clip.mp4")
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-threads", "2",
		"-protocol_whitelist", "file", "-f", string(s.container),
		"-ss", formatSeconds(start), "-t", formatSeconds(s.ClipLength()), "-i", s.path,
		"-map", "0:v:0", "-an", "-sn", "-dn", "-map_metadata", "-1",
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p",
		"-movflags", "+faststart", "-fs", strconv.Itoa(MaxClipBytes), "-f", "mp4", out}
	if err := s.p.runFFmpeg(ctx, s.dir, args); err != nil {
		return nil, err
	}
	data, err := readLimited(out, MaxClipBytes)
	if err != nil {
		return nil, err
	}
	// 出力を確認する(MP4であり、長さが想定内であること)
	if c, err := Sniff(data); err != nil || c != ContainerMOV {
		return nil, ErrUnreadable
	}
	info, err := s.p.probe(ctx, s.dir, out, ContainerMOV)
	if err != nil || info.DurationSec > ClipSeconds+0.5 {
		return nil, ErrUnreadable
	}
	return data, nil
}

// inputArgs は、入力を安全に読むための共通の引数(形式を明示、プロトコルは file のみ)。
func (s *Source) inputArgs() []string {
	return []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-threads", "2",
		"-protocol_whitelist", "file", "-f", string(s.container), "-i", s.path}
}

func formatSeconds(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

func readLimited(path string, max int64) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, ErrUnreadable
	}
	if st.Size() == 0 || st.Size() > max {
		return nil, ErrTooLarge
	}
	return os.ReadFile(path)
}

type probeOutput struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType string `json:"codec_type"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
	} `json:"streams"`
}

func (p *Processor) probe(ctx context.Context, dir, path string, container Container) (Info, error) {
	out, err := p.run(ctx, p.ffprobe, dir, "-v", "error", "-protocol_whitelist", "file", "-f", string(container),
		"-print_format", "json", "-show_format", "-show_streams", path)
	if err != nil {
		return Info{}, ErrUnreadable
	}
	var parsed probeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return Info{}, ErrUnreadable
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64)
	if err != nil || math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return Info{}, ErrUnreadable
	}
	info := Info{DurationSec: duration}
	for _, s := range parsed.Streams {
		if s.CodecType == "video" {
			info.Width, info.Height = s.Width, s.Height
			return info, nil
		}
	}
	return Info{}, ErrUnreadable // 映像が無い
}

func (p *Processor) runFFmpeg(ctx context.Context, dir string, args []string) error {
	_, err := p.run(ctx, p.ffmpeg, dir, args...)
	if err != nil {
		return ErrUnreadable
	}
	return nil
}

// cappedBuffer は出力を一定量までしか溜めないバッファ(外部プログラムの出力でメモリを使い切られないように)。
type cappedBuffer struct {
	buf bytes.Buffer
	max int
}

func (c *cappedBuffer) Write(b []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(b) > room {
			c.buf.Write(b[:room])
		} else {
			c.buf.Write(b)
		}
	}
	return len(b), nil
}

// run は外部プログラムを、シェルを介さず、最小限の環境変数で、時間制限付きで実行する。
func (p *Processor) run(ctx context.Context, bin, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir}
	stdout := &cappedBuffer{max: 1 << 20}
	stderr := &cappedBuffer{max: 8 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("video: %s failed: %w: %s", filepath.Base(bin), err, strings.TrimSpace(stderr.buf.String()))
	}
	return stdout.buf.Bytes(), nil
}
