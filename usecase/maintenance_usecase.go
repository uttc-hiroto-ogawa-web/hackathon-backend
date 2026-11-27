package usecase

import (
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hackathon-backend/dao"
)

const (
	settingMaintenance       = "maintenance"
	maintenanceCacheTTL      = 3 * time.Second
	maxMaintenanceMessage    = 200
	defaultMaintenanceNotice = "ただいまメンテナンス中です。ご不便をおかけしますが、しばらくしてからもう一度お試しください。"
)

// MaintenanceState はメンテナンスモードの状態。
type MaintenanceState struct {
	Enabled bool   `json:"enabled"`
	Message string `json:"message"`
}

// MaintenanceService はメンテナンスモードの状態を保持する(DBに保存し、短時間メモリに保持する)。
//
// 初期状態(まだ一度も設定されていないとき)は、環境変数 MAINTENANCE_DEFAULT_ON(既定: true)に従う。
// つまり既定ではメンテナンスモードで、管理運用者が管理画面で解除するまで、一般の利用者には使えない。
type MaintenanceService struct {
	dao       dao.SettingsDAO
	defaultOn bool
	mu        sync.Mutex
	cached    MaintenanceState
	cachedAt  time.Time
	loaded    bool
}

func NewMaintenanceService(d dao.SettingsDAO, defaultOn bool) *MaintenanceService {
	return &MaintenanceService{dao: d, defaultOn: defaultOn}
}

func (m *MaintenanceService) initial() MaintenanceState {
	return MaintenanceState{Enabled: m.defaultOn, Message: defaultMaintenanceNotice}
}

// State は現在の状態。DBを読めないときは、最後に分かっていた状態(まだ無ければ初期状態)を返す。
func (m *MaintenanceService) State() MaintenanceState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loaded && time.Since(m.cachedAt) < maintenanceCacheTTL {
		return m.cached
	}
	value, found, err := m.dao.Get(settingMaintenance)
	switch {
	case err != nil:
		log.Printf("[maintenance] failed to read setting: %v", err)
		if !m.loaded {
			m.cached = m.initial()
		}
	case !found:
		m.cached = m.initial()
	default:
		var st MaintenanceState
		if jsonErr := json.Unmarshal([]byte(value), &st); jsonErr != nil {
			log.Printf("[maintenance] invalid setting value: %v", jsonErr)
			st = m.initial()
		}
		if strings.TrimSpace(st.Message) == "" {
			st.Message = defaultMaintenanceNotice
		}
		m.cached = st
	}
	m.loaded = true
	m.cachedAt = time.Now()
	return m.cached
}

// Set はメンテナンスモードを切り替える。表示するメッセージは任意(空なら既定の文)。
func (m *MaintenanceService) Set(enabled bool, message string, updatedBy uint) (MaintenanceState, error) {
	message = strings.TrimSpace(message)
	if utf8.RuneCountInString(message) > maxMaintenanceMessage {
		return MaintenanceState{}, invalid("message", "メッセージは200文字以内で入力してください。")
	}
	for _, r := range message {
		if r < 0x20 && r != '\n' {
			return MaintenanceState{}, invalid("message", "メッセージに使用できない文字が含まれています。")
		}
	}
	if message == "" {
		message = defaultMaintenanceNotice
	}
	st := MaintenanceState{Enabled: enabled, Message: message}
	b, err := json.Marshal(st)
	if err != nil {
		return MaintenanceState{}, err
	}
	if err := m.dao.Set(settingMaintenance, string(b), updatedBy); err != nil {
		return MaintenanceState{}, err
	}
	m.mu.Lock()
	m.cached, m.cachedAt, m.loaded = st, time.Now(), true
	m.mu.Unlock()
	return st, nil
}
