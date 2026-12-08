package mailer

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"time"

	"hackathon-backend/dao"
)

// Worker は、送信待ち(email_outbox)のメールを、少しずつ送る。
// 送信待ちはDBに残るので、インスタンスが止まっても失われない。複数インスタンスでも、確保(Claim)で二重送信を防ぐ。
//
// 注意: Cloud Runの既定(リクエスト処理中だけCPUを割り当てる設定)では、リクエストの合間はこの処理が進まない。
// 一斉配信を確実に・早く送りたい場合は、CPUを常時割り当てにする(--no-cpu-throttling)か、
// Cloud Schedulerから定期的にアクセスして、インスタンスを起こしておく。
type Worker struct {
	outbox   dao.OutboxDAO
	sender   Sender
	interval time.Duration
	// perSecond は1秒あたりの送信数の上限(SMTPサーバーの制限に当たらないように)
	pause time.Duration
}

func NewWorker(outbox dao.OutboxDAO, sender Sender) *Worker {
	return &Worker{outbox: outbox, sender: sender, interval: 10 * time.Second, pause: 250 * time.Millisecond}
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Start はバックグラウンドで送信を始める。
func (w *Worker) Start() {
	go func() {
		purgeAt := time.Now()
		for {
			w.runOnce()
			if time.Since(purgeAt) > 24*time.Hour {
				purgeAt = time.Now()
				// 送信済み・失敗したメールは、30日で削除する
				if n, err := w.outbox.PurgeOld(time.Now().AddDate(0, 0, -30)); err != nil {
					log.Printf("[mail] purge failed: %v", err)
				} else if n > 0 {
					log.Printf("[mail] purged %d old emails", n)
				}
			}
			time.Sleep(w.interval)
		}
	}()
}

func (w *Worker) runOnce() {
	// 確保したまま10分以上止まっているものは、送信待ちに戻す
	if err := w.outbox.ReleaseStale(time.Now().Add(-10 * time.Minute)); err != nil {
		log.Printf("[mail] release stale failed: %v", err)
	}
	for {
		rows, err := w.outbox.Claim(newToken(), 20)
		if err != nil {
			log.Printf("[mail] claim failed: %v", err)
			return
		}
		if len(rows) == 0 {
			return
		}
		for _, row := range rows {
			if err := w.sender.Send(string(row.ToEmail), row.Subject, row.Body); err != nil {
				log.Printf("[mail] send failed (id=%d kind=%s attempt=%d): %v", row.ID, row.Kind, row.Attempts+1, err)
				_ = w.outbox.MarkFailed(row.ID, err.Error())
			} else {
				_ = w.outbox.MarkSent(row.ID)
			}
			time.Sleep(w.pause)
		}
	}
}
