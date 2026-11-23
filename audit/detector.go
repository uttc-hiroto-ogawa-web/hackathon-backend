package audit

import (
	"sync"
	"time"
)

// Rule は異常検知のルール。「window の間に threshold 回以上」で発火する。
type Rule struct {
	Name      string
	Window    time.Duration
	Threshold int
	// Cooldown の間は、同じ対象について再度発火させない(ログが埋まらないように)
	Cooldown time.Duration
	// BlockFor が0より大きければ、発火した対象を、その間 Blocked として扱う(該当の操作を一時的に止める)
	BlockFor time.Duration
}

// 既定のルール。値は「通常の利用では届かない」水準にしてある。
var (
	// 短時間の大量アップロード(出品・動画・画像・アバター・価格分析など、重い送信系)。ユーザーごと。
	RuleUploadBurst = Rule{Name: "upload_burst", Window: 5 * time.Minute, Threshold: 12, Cooldown: 10 * time.Minute, BlockFor: 15 * time.Minute}
	// 認証の失敗(401/403)の連続。IPごと。総当たりやトークンの試行の兆候。
	RuleAuthFailures = Rule{Name: "auth_failures", Window: 5 * time.Minute, Threshold: 20, Cooldown: 10 * time.Minute}
	// 回数制限(429)に何度も当たる。ユーザーごと。自動化されたアクセスの兆候。
	RuleRateLimited = Rule{Name: "rate_limited", Window: 5 * time.Minute, Threshold: 10, Cooldown: 10 * time.Minute}
	// 短時間の大量購入。ユーザーごと。
	RulePurchaseBurst = Rule{Name: "purchase_burst", Window: 5 * time.Minute, Threshold: 10, Cooldown: 10 * time.Minute}
	// 1日のAI利用上限への到達。ユーザーごと(1回で発火)。
	RuleQuotaExceeded = Rule{Name: "ai_quota_exceeded", Window: time.Hour, Threshold: 1, Cooldown: time.Hour}
)

// Detector はメモリ上のスライディングウィンドウで、ルールに当てはまる操作の集中を検知する。
// 状態はインスタンスごと(複数インスタンスでは、検知はインスタンス単位になる)。
type Detector struct {
	mu      sync.Mutex
	hits    map[string][]time.Time
	alerted map[string]time.Time
	blocked map[string]time.Time
	now     func() time.Time
}

func NewDetector() *Detector {
	return &Detector{
		hits:    map[string][]time.Time{},
		alerted: map[string]time.Time{},
		blocked: map[string]time.Time{},
		now:     time.Now,
	}
}

// Observe は、key(例: "user:12" "ip:203.0.113.5")についてルールに当てはまる操作が1回あったことを記録する。
// 今回の記録で新たに発火したら true を返す。
func (d *Detector) Observe(rule Rule, key string) bool {
	now := d.now()
	k := rule.Name + "|" + key

	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune(now)

	cutoff := now.Add(-rule.Window)
	times := d.hits[k][:0:0]
	for _, t := range d.hits[k] {
		if t.After(cutoff) {
			times = append(times, t)
		}
	}
	times = append(times, now)
	d.hits[k] = times

	if len(times) < rule.Threshold {
		return false
	}
	if last, ok := d.alerted[k]; ok && now.Sub(last) < rule.Cooldown {
		return false
	}
	d.alerted[k] = now
	if rule.BlockFor > 0 {
		d.blocked[k] = now.Add(rule.BlockFor)
	}
	return true
}

// Blocked は、ルールによって一時的に止められているかと、解除される時刻を返す。
func (d *Detector) Blocked(rule Rule, key string) (time.Time, bool) {
	now := d.now()
	k := rule.Name + "|" + key
	d.mu.Lock()
	defer d.mu.Unlock()
	until, ok := d.blocked[k]
	if !ok {
		return time.Time{}, false
	}
	if !now.Before(until) {
		delete(d.blocked, k)
		return time.Time{}, false
	}
	return until, true
}

// prune は、メモリが増え続けないよう、期限の切れた項目を掃除する(件数が多いときだけ)。
func (d *Detector) prune(now time.Time) {
	if len(d.hits)+len(d.alerted)+len(d.blocked) < 20000 {
		return
	}
	for k, times := range d.hits {
		if len(times) == 0 || now.Sub(times[len(times)-1]) > time.Hour {
			delete(d.hits, k)
		}
	}
	for k, t := range d.alerted {
		if now.Sub(t) > time.Hour {
			delete(d.alerted, k)
		}
	}
	for k, t := range d.blocked {
		if now.After(t) {
			delete(d.blocked, k)
		}
	}
}
