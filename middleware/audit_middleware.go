package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hackathon-backend/audit"
	"hackathon-backend/model"

	"github.com/gin-gonic/gin"
)

// 異常検知・監査ログのための、ルートの分類(ルートの形 "METHOD /api/..." で判定する)。
var (
	// 重い送信系の操作。短時間に大量に行うと、異常として検知する(検知後は一時的に止める)。
	uploadActions = map[string]bool{
		"POST /api/products":         true, // 出品(画像つき)
		"POST /api/ai/shorten-video": true, // 動画の短縮
		"POST /api/ai/analyze-image": true,
		"POST /api/price/analyze":    true,
		"PUT /api/users/me/avatar":   true,
	}
	// 頻繁に呼ばれるため、監査ログには残さない(回数制限と異常検知の対象にはなる)
	auditSkipped = map[string]bool{
		"POST /api/products/:id/view": true,
		"POST /api/users/heartbeat":   true,
		"POST /api/i18n/translate":    true, // 画面を開くたびに呼ばれる(本文は記録しないが、件数が多いため)
	}
)

const (
	// CtxKeyAuditDetail は、ハンドラが監査ログの詳細に追記したい文字列(変更の内容・理由など)を入れるキー。
	CtxKeyAuditDetail   = "audit_detail"
	ctxKeyQuotaExceeded = "audit_quota_exceeded"
	ctxKeyBlocked       = "audit_blocked"
)

// AuditMiddleware は、操作を監査ログに記録し、異常(短時間の大量アップロード・認証失敗の連続など)を検知する。
// 全ルートの外側(CORSなどの後ろ・認証の前)に置く。認証後のユーザーIDは、ハンドラの後に読む。
//
// 記録するのは、状態を変える操作(POST/PUT/PATCH/DELETE)と、失敗(401/403/429/5xx)。
// 記録の内容は「時刻・ユーザーID・IP・ルートの形・ステータス」だけで、本文やトークンは含めない。
func AuditMiddleware(logger *audit.Logger, det *audit.Detector) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		route := c.FullPath()
		if route == "" || route == "/health" {
			return // 該当ルートが無い(404)・ヘルスチェックは対象外
		}
		method := c.Request.Method
		action := method + " " + route
		status := c.Writer.Status()
		ip := RequestIP(c)

		var uid *uint
		userKey := ""
		if id, ok := CurrentUserID(c); ok {
			uid = &id
			userKey = "user:" + strconv.FormatUint(uint64(id), 10)
		}

		isWrite := method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
		// 管理画面は、閲覧(GET)も含めてすべて記録する(個人情報を見たことの記録)
		isAdmin := strings.HasPrefix(route, "/api/admin/")
		failure := status == http.StatusUnauthorized || status == http.StatusForbidden ||
			status == http.StatusTooManyRequests || status >= 500
		if (isWrite || failure || isAdmin) && !auditSkipped[action] {
			detail := ""
			if blocked, _ := c.Get(ctxKeyBlocked); blocked == true {
				detail = "temporarily_blocked"
			}
			// 対象のID(ルートの :id など)を残す。リクエスト本文は記録しない
			if len(c.Params) > 0 {
				params := make([]string, 0, len(c.Params))
				for _, p := range c.Params {
					params = append(params, p.Key+"="+p.Value)
				}
				if detail != "" {
					detail += " "
				}
				detail += strings.Join(params, " ")
			}
			// 管理操作が自分の理由・変更内容を詳しく残したいときは、c.Set(CtxKeyAuditDetail, "...") で追記する
			if extra, ok := c.Get(CtxKeyAuditDetail); ok {
				if text, ok := extra.(string); ok && text != "" {
					detail += " | " + text
				}
			}
			category, summary := audit.Classify(action)
			logType := audit.TypeHTTP
			if isAdmin {
				logType = audit.TypeAdmin
			}
			logger.Record(model.AuditLog{
				UserID: uid, Type: logType, Action: action, Category: category, Summary: summary, Status: status,
				IP: ip, UserAgent: c.GetHeader("User-Agent"), Detail: detail,
			})
		}

		anomaly := func(rule audit.Rule, who string) {
			logger.Record(model.AuditLog{
				UserID: uid, Type: audit.TypeAnomaly, Action: rule.Name, Category: model.CategorySecurity,
				Summary: "異常を検知: " + rule.Name, Status: status, IP: ip,
				UserAgent: c.GetHeader("User-Agent"),
				Detail:    fmt.Sprintf("%s: %d回以上/%s (%s)", who, rule.Threshold, rule.Window, action),
			})
		}

		if userKey != "" {
			if uploadActions[action] && det.Observe(audit.RuleUploadBurst, userKey) {
				anomaly(audit.RuleUploadBurst, userKey)
			}
			if status == http.StatusTooManyRequests && det.Observe(audit.RuleRateLimited, userKey) {
				anomaly(audit.RuleRateLimited, userKey)
			}
			if action == "POST /api/products/:id/purchase" && det.Observe(audit.RulePurchaseBurst, userKey) {
				anomaly(audit.RulePurchaseBurst, userKey)
			}
			if exceeded, _ := c.Get(ctxKeyQuotaExceeded); exceeded == true && det.Observe(audit.RuleQuotaExceeded, userKey) {
				logger.Record(model.AuditLog{
					UserID: uid, Type: audit.TypeQuota, Action: audit.RuleQuotaExceeded.Name, Category: model.CategorySecurity,
					Summary: "AIの1日の利用上限に到達", Status: status, IP: ip, Detail: action,
				})
			}
		}
		if (status == http.StatusUnauthorized || status == http.StatusForbidden) && det.Observe(audit.RuleAuthFailures, "ip:"+ip) {
			anomaly(audit.RuleAuthFailures, "ip:"+ip)
		}
	}
}

// UploadGuard は、短時間の大量アップロードを検知されたユーザーの、重い送信系の操作を一時的に止める。
// AuthMiddleware の後ろの、重い送信系のルートに置く。
func UploadGuard(det *audit.Detector) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := CurrentUserID(c)
		if !ok {
			c.Next()
			return
		}
		key := "user:" + strconv.FormatUint(uint64(id), 10)
		if until, blocked := det.Blocked(audit.RuleUploadBurst, key); blocked {
			c.Set(ctxKeyBlocked, true)
			c.Header("Retry-After", strconv.Itoa(int(time.Until(until).Seconds())+1))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "短時間に操作が集中したため、一時的に出品・アップロードを停止しています。しばらくしてからお試しください。",
				"code":  "TEMPORARILY_BLOCKED",
			})
			return
		}
		c.Next()
	}
}
