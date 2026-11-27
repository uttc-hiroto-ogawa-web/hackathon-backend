// Package mailer はメール(送信専用・no-reply)の送信。SMTPサーバー(SendGrid・Amazon SES・Gmailのアプリパスワードなど)経由で送る。
//
// 安全のための方針:
//   - 宛先・件名・差出人に改行を含めない(メールヘッダーインジェクションの防止)。宛先は net/mail で解釈できるものだけ。
//   - 件名はRFC 2047で、本文はUTF-8のbase64で符号化する(本文中の文字がヘッダーとして解釈されることはない)。
//   - 認証情報は、TLS(STARTTLS または 465番の暗黙のTLS)に切り替えた後でしか送らない。
//   - 接続・送信にタイムアウトを付ける。
package mailer

import (
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// Config はSMTPの設定。Host が空なら、メールは送られない(Enabled が false)。
type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string // 例: no-reply@example.com
	FromName string // 例: フリマアプリ運営
}

// Enabled は、メールを送れる設定か。
func (c Config) Enabled() bool { return c.Host != "" && c.From != "" }

// Sender はメールを1通送る。
type Sender interface {
	Send(to, subject, body string) error
}

type smtpSender struct{ cfg Config }

// New はSMTPで送る Sender を返す。
func New(cfg Config) Sender { return &smtpSender{cfg: cfg} }

var errHeader = errors.New("mailer: header contains line breaks")

func cleanHeader(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", errHeader
	}
	return strings.TrimSpace(s), nil
}

// Build はメール全体(ヘッダー+本文)を組み立てる。送信とテストで共通に使う。
func Build(cfg Config, to, subject, body string, now time.Time) ([]byte, error) {
	to, err := cleanHeader(to)
	if err != nil {
		return nil, err
	}
	subject, err = cleanHeader(subject)
	if err != nil {
		return nil, err
	}
	addr, err := mail.ParseAddress(to)
	if err != nil || addr.Address != to {
		return nil, fmt.Errorf("mailer: invalid recipient address")
	}
	from, err := cleanHeader(cfg.From)
	if err != nil {
		return nil, err
	}
	fromName, err := cleanHeader(cfg.FromName)
	if err != nil {
		return nil, err
	}
	fromHeader := (&mail.Address{Name: fromName, Address: from}).String()

	var b strings.Builder
	b.WriteString("From: " + fromHeader + "\r\n")
	b.WriteString("To: " + addr.Address + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + now.Format(time.RFC1123Z) + "\r\n")
	// 返信を受け付けない送信専用のメールであることを示す
	b.WriteString("Auto-Submitted: auto-generated\r\n")
	b.WriteString("X-Auto-Response-Suppress: All\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(body, "\r\n", "\n")))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded + "\r\n")
	return []byte(b.String()), nil
}

func (s *smtpSender) Send(to, subject, body string) error {
	cfg := s.cfg
	if !cfg.Enabled() {
		return errors.New("mailer: SMTP is not configured")
	}
	msg, err := Build(cfg, to, subject, body, time.Now())
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port))
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	if cfg.Port == 465 { // 暗黙のTLS
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("mailer: connect: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return fmt.Errorf("mailer: smtp client: %w", err)
	}
	defer client.Close()
	if cfg.Port != 465 {
		// STARTTLS必須。TLSにできないサーバーには、認証情報もメールも送らない
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("mailer: server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("mailer: starttls: %w", err)
		}
	}
	if cfg.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return fmt.Errorf("mailer: auth: %w", err)
		}
	}
	if err := client.Mail(cfg.From); err != nil {
		return fmt.Errorf("mailer: mail from: %w", err)
	}
	if err := client.Rcpt(strings.TrimSpace(to)); err != nil {
		return fmt.Errorf("mailer: rcpt: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("mailer: data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("mailer: write: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mailer: close data: %w", err)
	}
	return client.Quit()
}
