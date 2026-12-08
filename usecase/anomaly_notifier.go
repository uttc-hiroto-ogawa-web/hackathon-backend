package usecase

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/secure"
)

const (
	// 異常検知のメールは、まとめて(ダイジェスト)この間隔以上あけて送る。大量に検知されても、メールが洪水にならないように。
	anomalyDigestInterval = 5 * time.Minute
	anomalyMaxPerDigest   = 20
	anomalyBufferMax      = 200
)

// AnomalyNotifier は、異常検知(短時間の大量アップロードなど)を、管理者の登録メールアドレスに知らせる。
// 検知のたびに送らず、一定間隔でまとめて1通にする。
type AnomalyNotifier struct {
	adminDAO dao.AdminDAO
	outbox   dao.OutboxDAO
	siteURL  string
	mu       sync.Mutex
	pending  []model.AuditLog
	dropped  int
}

func NewAnomalyNotifier(adminDAO dao.AdminDAO, outbox dao.OutboxDAO, siteURL string) *AnomalyNotifier {
	return &AnomalyNotifier{adminDAO: adminDAO, outbox: outbox, siteURL: strings.TrimRight(siteURL, "/")}
}

// Observe は異常検知のログを1件受け取る(audit.Logger から呼ばれる。待たない)。
func (n *AnomalyNotifier) Observe(e model.AuditLog) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.pending) >= anomalyBufferMax {
		n.dropped++
		return
	}
	n.pending = append(n.pending, e)
}

// Start はバックグラウンドで、溜まった検知をまとめて通知する。
func (n *AnomalyNotifier) Start() {
	go func() {
		for {
			time.Sleep(anomalyDigestInterval)
			n.flush()
		}
	}()
}

func (n *AnomalyNotifier) flush() {
	n.mu.Lock()
	events, dropped := n.pending, n.dropped
	n.pending, n.dropped = nil, 0
	n.mu.Unlock()
	if len(events) == 0 {
		return
	}
	emails, err := n.adminDAO.NotifyEmails()
	if err != nil {
		log.Printf("[anomaly] failed to list admin emails: %v", err)
		return
	}
	if len(emails) == 0 {
		log.Printf("[anomaly] %d anomalies detected but no admin has a registered email", len(events))
		return
	}

	var b strings.Builder
	fmt.Fprintf(&b, "異常の可能性がある操作を %d 件検知しました。\n\n", len(events)+dropped)
	for i, e := range events {
		if i >= anomalyMaxPerDigest {
			fmt.Fprintf(&b, "...ほか %d 件\n", len(events)-anomalyMaxPerDigest)
			break
		}
		user := "未ログイン"
		if e.UserID != nil {
			user = fmt.Sprintf("ユーザーID %d", *e.UserID)
		}
		fmt.Fprintf(&b, "- %s / %s / %s / IP %s\n  %s\n", e.CreatedAt.In(jst).Format("2006-01-02 15:04"), e.Summary, user, e.IP, e.Detail)
	}
	if dropped > 0 {
		fmt.Fprintf(&b, "(ほか %d 件は、件数が多いため省略しました)\n", dropped)
	}
	if n.siteURL != "" {
		b.WriteString("\n詳細は、管理画面の操作ログ(カテゴリ: セキュリティ)で確認できます。\n" + n.siteURL + "/admin/logs\n")
	}
	b.WriteString("\nこのメールは送信専用です。返信しても届きません。\n")

	rows := make([]model.EmailOutbox, 0, len(emails))
	for _, to := range emails {
		rows = append(rows, model.EmailOutbox{ToEmail: secure.Text(to), Subject: "【フリマアプリ】異常を検知しました", Body: b.String(), Kind: "anomaly"})
	}
	if err := n.outbox.Enqueue(rows); err != nil {
		log.Printf("[anomaly] failed to queue emails: %v", err)
	}
}
