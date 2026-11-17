package pricing

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// 検索APIが返す画像URLを、サーバー側で取得するための安全なフェッチャー。
// 画像URLは外部サイトから受け取った「信頼できない入力」なので、SSRF(社内ネットワークやメタデータサーバーへの
// アクセス)を防ぐため次を全て満たすものだけ取得する。
//   - https のみ
//   - ホスト名が許可ドメイン(楽天・Yahoo!の画像配信ドメイン)のサブドメイン
//   - 接続先のIPアドレスが、プライベート/ループバック/リンクローカル(169.254.169.254 等)/未指定でない
//     (DNSの再束縛対策として、名前解決後の「実際に接続するIP」で検査する)
//   - リダイレクトは、リダイレクト先も同じ検査を通す(最大2回)
//   - 応答は画像(JPEG/PNG/GIF/WebP)で、サイズが上限以下
const maxCandidateImageBytes = 1 << 20 // 1MB

var allowedImageHostSuffixes = []string{
	".rakuten.co.jp",
	".r10s.jp",
	".yimg.jp",
	".yahoo.co.jp",
}

// ImageFetcher は許可ドメインの画像を安全に取得する。
type ImageFetcher struct {
	client *http.Client
}

func NewImageFetcher() *ImageFetcher {
	return newImageFetcher(true)
}

// newImageFetcher の checkIP=false はテスト専用(ローカルのテストサーバーへ接続するため)。
func newImageFetcher(checkIP bool) *ImageFetcher {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if checkIP {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || isForbiddenIP(ip) {
				return fmt.Errorf("pricing: connection to %q is not allowed", host)
			}
			return nil
		}
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		MaxIdleConns:          20,
		IdleConnTimeout:       30 * time.Second,
		Proxy:                 nil, // 環境変数のプロキシ経由にしない
	}
	return &ImageFetcher{client: &http.Client{
		Transport: transport,
		Timeout:   12 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 2 {
				return errors.New("pricing: too many redirects")
			}
			return validateImageURL(req.URL)
		},
	}}
}

func isForbiddenIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast()
}

// validateImageURL は、https かつ許可ドメインかを確認する。
func validateImageURL(u *url.URL) error {
	if u.Scheme != "https" {
		return errors.New("pricing: image url must be https")
	}
	if u.User != nil {
		return errors.New("pricing: image url must not contain credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || net.ParseIP(host) != nil {
		return errors.New("pricing: image host must be a domain name")
	}
	for _, suffix := range allowedImageHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return nil
		}
	}
	return fmt.Errorf("pricing: image host %q is not allowed", host)
}

// Fetch は画像を取得し、(バイト列, MIMEタイプ)を返す。
func (f *ImageFetcher) Fetch(ctx context.Context, rawURL string) ([]byte, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, "", err
	}
	if err := validateImageURL(u); err != nil {
		return nil, "", err
	}
	return f.fetch(ctx, u)
}

func (f *ImageFetcher) fetch(ctx context.Context, u *url.URL) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "image/jpeg,image/png,image/gif,image/webp")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("pricing: image status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCandidateImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxCandidateImageBytes {
		return nil, "", errors.New("pricing: image too large")
	}
	// Content-Typeは信用せず、中身から判定する
	mime := http.DetectContentType(data)
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return data, mime, nil
	}
	return nil, "", fmt.Errorf("pricing: unsupported image type %q", mime)
}
