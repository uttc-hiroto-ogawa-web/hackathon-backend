package dao

import (
	"errors"
	"html"
	"strings"
	"time"

	"hackathon-backend/model"
	"hackathon-backend/secure"
	"hackathon-backend/util"

	"gorm.io/gorm"
)

// ActivitySearch は操作ログ・利用履歴の検索条件(入力の検証は usecase で済んだもの)。
type ActivitySearch struct {
	// UserID があれば、そのユーザーの利用履歴(操作ログ + 購入 + 売却 + メッセージの送受信)。なければ全ユーザーの操作ログ。
	UserID     *uint
	Keywords   []string // すべての語を含むものだけ(語ごとに、いずれかの項目に含まれていればよい)
	Exclude    []string // いずれかの語が含まれていたら除外
	Categories []string // 空ならすべて
	Username   string   // 操作したユーザー名(完全一致。暗号化して保存しているため部分一致はできない)。全ユーザーの操作ログでのみ使う
	From, To   *time.Time
	Sort       string // time | category | user
	Order      string // asc | desc
}

// ActivityRow はログの1行。
type ActivityRow struct {
	ID        string      `json:"id"` // 例: "audit:123" "purchase:5" "message:9"
	At        time.Time   `gorm:"column:occurred_at" json:"at"`
	UserID    *uint       `json:"user_id"`
	Username  secure.Text `json:"username"`
	Category  string      `json:"category"`
	Summary   string      `json:"summary"`
	Action    string      `json:"action"`
	Status    int         `json:"status"`
	IP        string      `json:"ip"`
	UserAgent string      `json:"user_agent"`
	Detail    string      `json:"detail"`
	Type      string      `json:"type"` // http | admin | anomaly | quota | purchase | sale | message
	// ExtraStatus は、1つの行に2つのステータスを見せるときの、2つ目(メッセージの送信: 保存されたメッセージの記録の200)。0なら無し。
	ExtraStatus int `json:"extra_status"`
}

type AdminActivityDAO interface {
	Search(s ActivitySearch, page, limit int) ([]ActivityRow, int64, error)
	// FindMessage はメッセージを1件返す(管理画面での内容の閲覧用。いなければ nil)。
	FindMessage(id uint) (*model.Message, error)
}

type adminActivityDAO struct{ db *gorm.DB }

func NewAdminActivityDAO(db *gorm.DB) AdminActivityDAO { return &adminActivityDAO{db: db} }

// メッセージの送信は、「送信の操作(監査ログ・HTTP 201)」と「保存されたメッセージ(HTTP 200)」を1つの行にまとめて見せる。
// 監査ログ側の成功した送信(2xx)は、メッセージの行に置き換わるので、ここでは除く(失敗した送信は、そのまま残る)。
// 送信の操作者のIP・ブラウザは、送信時に監査ログへ残した「メッセージID」(audit.MessageRef)で結び付ける。
const (
	sendActionRoute = "POST /api/messages"
)

// 1つの行に表示するステータスは、送信の操作(POST)の結果(監査ログに無ければ 201)と、
// 保存されたメッセージの記録(200)の2つ。下のSQLの COALESCE(a.status, 201) と 200 がそれ。

// sendAuditLookup は、メッセージ(別名 m)の送信に対応する、監査ログの行(POST /api/messages の成功)のIDを1件選ぶ。
// 送信時に残した「メッセージID」が一致するものを優先し、無ければ(この機能より前の既存のログ)、同じ送信者の、
// 送信の時刻にいちばん近いものを選ぶ(前後10秒以内)。既存のログのデータは、変更しない。
const sendAuditLookup = `
	SELECT a2.id FROM audit_logs a2
	WHERE a2.user_id = m.sender_id AND a2.action = '` + sendActionRoute + `' AND a2.status BETWEEN 200 AND 299
	  AND a2.created_at BETWEEN m.created_at - INTERVAL 10 SECOND AND m.created_at + INTERVAL 10 SECOND
	ORDER BY (a2.detail = CONCAT(' | message_id=', m.id)) DESC,
	         ABS(TIMESTAMPDIFF(MICROSECOND, a2.created_at, m.created_at)) ASC
	LIMIT 1`

// sendAuditMerged は、監査ログの行(別名 a)が、メッセージの行にまとめられる(=単独では表示しない)ことを表す条件。
// 成功した送信の操作で、対応するメッセージが(前後10秒以内に)あるもの。メッセージが無いもの(削除済みなど)は、そのまま表示する。
const sendAuditMerged = `a.action = '` + sendActionRoute + `' AND a.status BETWEEN 200 AND 299
	AND EXISTS (SELECT 1 FROM messages mm WHERE mm.sender_id = a.user_id
	            AND mm.created_at BETWEEN a.created_at - INTERVAL 10 SECOND AND a.created_at + INTERVAL 10 SECOND)`

// 全ユーザーの操作ログ: 監査ログの表に、ユーザー名を結合する。メッセージの送信は、メッセージの行にまとめる。
const globalActivitySQL = `
	SELECT CONCAT('audit:', a.id) AS id, a.created_at AS occurred_at, a.user_id AS user_id, COALESCE(u.username, '') AS username,
	       a.category AS category, a.summary AS summary, a.action AS action, a.status AS status,
	       a.ip AS ip, a.user_agent AS user_agent, a.detail AS detail, a.type AS type, 0 AS extra_status
	FROM audit_logs a LEFT JOIN users u ON u.id = a.user_id
	WHERE NOT (` + sendAuditMerged + `)
	UNION ALL
	SELECT CONCAT('message:', m.id), m.created_at, m.sender_id, COALESCE(su.username, ''),
	       'message', CONCAT('ユーザーID ', m.receiver_id, ' へメッセージを送信'), '` + sendActionRoute + `',
	       COALESCE(a.status, 201), COALESCE(a.ip, ''), COALESCE(a.user_agent, ''),
	       CONCAT('メッセージID ', m.id, ' / ', CHAR_LENGTH(m.content), '文字', IF(m.product_id IS NULL, '', CONCAT(' / 商品ID ', m.product_id))),
	       'message', 200
	FROM messages m
	LEFT JOIN users su ON su.id = m.sender_id
	LEFT JOIN audit_logs a ON a.id = (` + sendAuditLookup + `)`

// 1人のユーザーの利用履歴: 操作ログ + 購入 + 売却 + メッセージ(送信は上と同じ形にまとめる。受信は受信の記録)。
// メッセージは「いつ・誰と・何文字」だけを見せ、本文は含めない(本文は、理由を記録したうえで別のAPIで見る)。
// そのため、キーワード検索でメッセージ本文を探られることもない。
// 商品名は保存時にHTMLエスケープされている(検索側で両方の形に一致させる)。
const userActivitySQL = `
	SELECT CONCAT('audit:', a.id) AS id, a.created_at AS occurred_at, a.user_id AS user_id, '' AS username,
	       a.category AS category, a.summary AS summary, a.action AS action, a.status AS status,
	       a.ip AS ip, a.user_agent AS user_agent, a.detail AS detail, a.type AS type, 0 AS extra_status
	FROM audit_logs a WHERE a.user_id = ?
	  AND NOT (` + sendAuditMerged + `)
	UNION ALL
	SELECT CONCAT('purchase:', pu.id), pu.purchased_at, pu.buyer_id, '',
	       'purchase', CONCAT('商品「', p.title, '」を購入'), '', 200, '', '',
	       CONCAT('商品ID ', p.id, ' / 価格 ', p.price, '円 / 出品者ID ', p.seller_id), 'purchase', 0
	FROM purchases pu JOIN products p ON p.id = pu.product_id WHERE pu.buyer_id = ?
	UNION ALL
	SELECT CONCAT('sale:', pu.id), pu.purchased_at, p.seller_id, '',
	       'purchase', CONCAT('商品「', p.title, '」が売れた'), '', 200, '', '',
	       CONCAT('商品ID ', p.id, ' / 価格 ', p.price, '円 / 購入者ID ', pu.buyer_id), 'sale', 0
	FROM purchases pu JOIN products p ON p.id = pu.product_id WHERE p.seller_id = ?
	UNION ALL
	SELECT CONCAT('message:', m.id), m.created_at, m.sender_id, '',
	       'message', CONCAT('ユーザーID ', m.receiver_id, ' へメッセージを送信'), '` + sendActionRoute + `',
	       COALESCE(a.status, 201), COALESCE(a.ip, ''), COALESCE(a.user_agent, ''),
	       CONCAT('メッセージID ', m.id, ' / ', CHAR_LENGTH(m.content), '文字', IF(m.product_id IS NULL, '', CONCAT(' / 商品ID ', m.product_id))),
	       'message', 200
	FROM messages m
	LEFT JOIN audit_logs a ON a.id = (` + sendAuditLookup + `)
	WHERE m.sender_id = ?
	UNION ALL
	SELECT CONCAT('message:', m.id), m.created_at, m.receiver_id, '',
	       'message', CONCAT('ユーザーID ', m.sender_id, ' からメッセージを受信'), '', 200, '', '',
	       CONCAT('メッセージID ', m.id, ' / ', CHAR_LENGTH(m.content), '文字', IF(m.product_id IS NULL, '', CONCAT(' / 商品ID ', m.product_id))),
	       'message', 0
	FROM messages m WHERE m.receiver_id = ?`

var activitySortColumns = map[string]string{
	"time":     "t.occurred_at",
	"category": "t.category",
	"user":     "t.user_id", // ユーザー名は暗号化して保存しているので、ユーザーIDで並べる
}

// activityFields はキーワードを探す項目(IPも探せるようにしている。メッセージ本文は含まない)。
// (ユーザー名は暗号化して保存しているため、キーワード検索の対象にはならない。ユーザー名は専用の欄で完全一致で探す)
var activityFields = []string{"t.summary", "t.action", "t.detail", "t.ip"}

// likePatterns は、キーワードに一致させるLIKEのパターン。
// 商品名などは保存時にHTMLエスケープされているため、入力そのままの形と、エスケープ後の形の両方で探す。
func likePatterns(term string) []string {
	raw := "%" + util.EscapeLike(term) + "%"
	escaped := "%" + util.EscapeLike(html.EscapeString(term)) + "%"
	if raw == escaped {
		return []string{raw}
	}
	return []string{raw, escaped}
}

func termCondition(term string) (string, []interface{}) {
	patterns := likePatterns(term)
	parts := make([]string, 0, len(activityFields)*len(patterns))
	args := make([]interface{}, 0, cap(parts))
	for _, f := range activityFields {
		for _, p := range patterns {
			parts = append(parts, f+" LIKE ?")
			args = append(args, p)
		}
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

func (d *adminActivityDAO) Search(s ActivitySearch, page, limit int) ([]ActivityRow, int64, error) {
	base := globalActivitySQL
	baseArgs := []interface{}{}
	if s.UserID != nil {
		base = userActivitySQL
		uid := *s.UserID
		baseArgs = []interface{}{uid, uid, uid, uid, uid}
	}

	where := []string{"1=1"}
	args := []interface{}{}
	for _, t := range s.Keywords {
		c, a := termCondition(t)
		where = append(where, c)
		args = append(args, a...)
	}
	for _, t := range s.Exclude {
		c, a := termCondition(t)
		where = append(where, "NOT "+c)
		args = append(args, a...)
	}
	if len(s.Categories) > 0 {
		where = append(where, "t.category IN ?")
		args = append(args, s.Categories)
	}
	if s.UserID == nil && s.Username != "" {
		h, err := secure.BlindIndex(secure.PurposeUsername, s.Username)
		if err != nil {
			return nil, 0, err
		}
		// 暗号化されたユーザー名は直接比べられないので、ハッシュ列で完全一致するユーザーのIDで絞り込む
		where = append(where, "t.user_id IN (SELECT id FROM users WHERE username_hash = ?)")
		args = append(args, h)
	}
	if s.From != nil {
		where = append(where, "t.occurred_at >= ?")
		args = append(args, *s.From)
	}
	if s.To != nil {
		where = append(where, "t.occurred_at < ?")
		args = append(args, *s.To)
	}
	whereSQL := strings.Join(where, " AND ")
	from := " FROM (" + base + ") t WHERE " + whereSQL

	var total int64
	if err := d.db.Raw("SELECT COUNT(*)"+from, append(append([]interface{}{}, baseArgs...), args...)...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}

	col, ok := activitySortColumns[s.Sort]
	if !ok || (s.UserID != nil && s.Sort == "user") {
		col = "t.occurred_at"
	}
	dir := "DESC"
	if strings.EqualFold(s.Order, "asc") {
		dir = "ASC"
	}
	query := "SELECT t.*" + from + " ORDER BY " + col + " " + dir + ", t.occurred_at DESC, t.id DESC LIMIT ? OFFSET ?"
	queryArgs := append(append(append([]interface{}{}, baseArgs...), args...), limit, (page-1)*limit)
	var rows []ActivityRow
	if err := d.db.Raw(query, queryArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (d *adminActivityDAO) FindMessage(id uint) (*model.Message, error) {
	var m model.Message
	err := d.db.Where("id = ?", id).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &m, err
}
