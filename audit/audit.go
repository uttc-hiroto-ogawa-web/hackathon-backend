// Package audit は監査ログの記録と、異常(短時間の大量アップロードなど)の検知を行う。
//
// 方針:
//   - 記録するのは「いつ・誰が(ユーザーID・IP)・何を(ルートの形)・結果(HTTPステータス)」だけ。
//     リクエスト本文・Authorizationヘッダー・パスワード・メッセージ内容・個人情報は記録しない。
//   - 記録は非同期(バッファ付きのチャネル → まとめてDBへ)。DBが遅くても、リクエストの処理は待たされない。
//     バッファが満杯のときは捨てる(捨てた数はログに出す)。可用性を、記録の完全性より優先する。
//   - 同じ内容を標準出力にJSONで出す。Cloud Loggingが拾うので、DBが使えなくても追跡できる。
package audit

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync/atomic"
	"time"

	"hackathon-backend/model"
)

// Event の種類(Type)。
const (
	TypeHTTP    = "http"
	TypeAnomaly = "anomaly"
	TypeQuota   = "quota"
	TypeAdmin   = "admin" // 管理画面の操作(閲覧を含む)
)

// Sink は監査ログの保存先(DAOが実装する)。
type Sink interface {
	InsertBatch(logs []model.AuditLog) error
	DeleteOlderThan(t time.Time) (int64, error)
}

const (
	bufferSize    = 2000
	flushInterval = 2 * time.Second
	flushBatch    = 100
	maxUA         = 200
	maxDetail     = 255
)

// Logger は非同期の監査ログ記録。
type Logger struct {
	sink    Sink
	ch      chan model.AuditLog
	dropped atomic.Int64
	// onAnomaly は、異常検知のログを記録するたびに呼ばれる(管理者へのメール通知用)。起動時に一度だけ設定する。
	onAnomaly func(model.AuditLog)
}

// SetOnAnomaly は、異常検知のログを記録するたびに呼ばれる関数を設定する。
func (l *Logger) SetOnAnomaly(f func(model.AuditLog)) { l.onAnomaly = f }

func NewLogger(sink Sink) *Logger {
	return &Logger{sink: sink, ch: make(chan model.AuditLog, bufferSize)}
}

// Record は1件を記録する(待たない)。
func (l *Logger) Record(e model.AuditLog) {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	e.UserAgent = clip(e.UserAgent, maxUA)
	e.Detail = clip(e.Detail, maxDetail)
	// Cloud Logging向け(severity は Cloud Logging が解釈する)
	sev := "INFO"
	if e.Type == TypeAnomaly {
		sev = "WARNING"
	}
	if b, err := json.Marshal(map[string]any{
		"severity": sev, "message": "audit", "audit_type": e.Type, "action": e.Action,
		"status": e.Status, "user_id": e.UserID, "ip": e.IP, "detail": e.Detail,
	}); err == nil {
		fmt.Fprintln(os.Stdout, string(b))
	}
	if e.Type == TypeAnomaly && l.onAnomaly != nil {
		l.onAnomaly(e)
	}
	select {
	case l.ch <- e:
	default:
		l.dropped.Add(1)
	}
}

// Start は、バッファのログをDBへまとめて書き込む処理と、古いログの削除(6時間ごと)を始める。
// retention が0以下なら、古いログを削除しない。
func (l *Logger) Start(retention time.Duration) {
	go l.writeLoop()
	if retention > 0 {
		go l.purgeLoop(retention)
	}
}

func (l *Logger) writeLoop() {
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	batch := make([]model.AuditLog, 0, flushBatch)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if err := l.sink.InsertBatch(batch); err != nil {
			log.Printf("[audit] failed to write %d entries: %v", len(batch), err)
		}
		batch = batch[:0]
		if n := l.dropped.Swap(0); n > 0 {
			log.Printf("[audit] %d entries were dropped because the buffer was full", n)
		}
	}
	for {
		select {
		case e := <-l.ch:
			batch = append(batch, e)
			if len(batch) >= flushBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// purgeLoop は、保持期間(retention)より古い操作ログを、起動時と6時間ごとに削除する。
// Cloud Runはインスタンスが止まることがあるため、1日1回ではなく、起動のたびにも実行する。
func (l *Logger) purgeLoop(retention time.Duration) {
	log.Printf("[audit] retention: keeping the last %.0f days of audit logs", retention.Hours()/24)
	for {
		if n, err := l.sink.DeleteOlderThan(time.Now().Add(-retention)); err != nil {
			log.Printf("[audit] purge failed: %v", err)
		} else if n > 0 {
			log.Printf("[audit] purged %d old entries", n)
		}
		time.Sleep(6 * time.Hour)
	}
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
