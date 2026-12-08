package usecase

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hackathon-backend/dao"
	"hackathon-backend/model"
)

// IdentityProvider はFirebase Authenticationの操作(アカウントの停止・再開、パスワード再設定のリンクの作成)。
type IdentityProvider interface {
	// SetDisabled はアカウントを無効化(true)または有効化(false)する。無効化するときは、発行済みのログインも失効させる。
	SetDisabled(ctx context.Context, firebaseUID string, disabled bool) error
	// HasPassword は、メール/パスワードでのログインが設定されているか(Google・Appleだけのアカウントはfalse)。
	HasPassword(ctx context.Context, firebaseUID string) (bool, error)
	// PasswordResetLink はパスワード再設定のリンクを作る(メールで本人にだけ送る。管理者には見せない)。
	PasswordResetLink(ctx context.Context, email string) (string, error)
}

// 利用者への状態の指定。
const (
	maxReasonRunes = 200
	minReasonRunes = 3
	maxRoleChanges = 20
)

// AdminUserDetail はユーザー詳細(管理画面)。
type AdminUserDetail struct {
	ID           uint               `json:"id"`
	Username     string             `json:"username"`
	Email        string             `json:"email"`
	Name         string             `json:"name"`
	Furigana     string             `json:"furigana"`
	Age          int                `json:"age"`
	Address      string             `json:"address"`
	AvatarURL    string             `json:"avatar_url"`
	Status       string             `json:"status"`
	Role         string             `json:"role"`
	CreatedAt    time.Time          `json:"created_at"`
	LastLoginAt  *time.Time         `json:"last_login_at"`
	LastActiveAt *time.Time         `json:"last_active_at"`
	Stats        dao.AdminUserStats `json:"stats"`
}

// RoleChangeInput は管理者権限の変更。Role が空なら権限の剥奪。
type RoleChangeInput struct {
	UserID uint   `json:"user_id"`
	Role   string `json:"role"`
}

// UserChangeInput はユーザーのアカウント変更(「保存」で一度に反映する)。
type UserChangeInput struct {
	Status            string `json:"status"`              // 空なら変更しない。active | suspended | withdrawn
	SendPasswordReset bool   `json:"send_password_reset"` // パスワード再設定のメールを本人に送る
	Reason            string `json:"reason"`              // 変更の理由(必須。操作ログに残る)
}

// UserChangeResult は変更の結果。Summary は操作ログに残す内容(リンクなどの秘密は含まない)。
type UserChangeResult struct {
	Status              string `json:"status"`
	PasswordResetQueued bool   `json:"password_reset_queued"`
	Summary             string `json:"-"`
}

// RevealedMessage は、理由を記録して閲覧したメッセージ。
type RevealedMessage struct {
	ID         uint      `json:"id"`
	SenderID   uint      `json:"sender_id"`
	ReceiverID uint      `json:"receiver_id"`
	ProductID  *uint     `json:"product_id,omitempty"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"created_at"`
	Summary    string    `json:"-"`
}

type AdminUsecase interface {
	RoleOf(userID uint) (string, error)
	ListAdmins() ([]dao.AdminEntry, error)
	ChangeRoles(actorID uint, changes []RoleChangeInput) (string, error)
	WithSessionRevoker(r SessionRevoker)
	SearchUsers(raw RawAdminUserSearch, page, limit int) ([]dao.AdminUserRow, int64, error)
	GetUser(id uint) (*AdminUserDetail, error)
	ApplyUserChange(ctx context.Context, actorID, targetID uint, in UserChangeInput) (*UserChangeResult, error)
	SearchActivities(userID *uint, raw RawActivitySearch, page, limit int) ([]dao.ActivityRow, int64, error)
	RevealMessage(actorID, targetUserID, messageID uint, reason string) (*RevealedMessage, error)
}

type adminUsecase struct {
	adminDAO    dao.AdminDAO
	userDAO     dao.AdminUserDAO
	activityDAO dao.AdminActivityDAO
	outbox      dao.OutboxDAO
	identity    IdentityProvider
	mailEnabled bool
	siteName    string
	// sessions は、権限を外したときに、その人の管理画面のセッションを失効させる(設定されていれば)
	sessions SessionRevoker
}

// SessionRevoker は、ユーザーの管理画面のセッションを、すべて失効させる。
type SessionRevoker interface {
	RevokeUserSessions(userID uint) error
}

func NewAdminUsecase(adminDAO dao.AdminDAO, userDAO dao.AdminUserDAO, activityDAO dao.AdminActivityDAO,
	outbox dao.OutboxDAO, identity IdentityProvider, mailEnabled bool) AdminUsecase {
	return &adminUsecase{adminDAO: adminDAO, userDAO: userDAO, activityDAO: activityDAO,
		outbox: outbox, identity: identity, mailEnabled: mailEnabled, siteName: "フリマアプリ"}
}

// WithSessionRevoker は、権限を外したときにセッションを失効させる処理を設定する。
func (u *adminUsecase) WithSessionRevoker(r SessionRevoker) { u.sessions = r }

func (u *adminUsecase) RoleOf(userID uint) (string, error) { return u.adminDAO.GetRole(userID) }

func (u *adminUsecase) ListAdmins() ([]dao.AdminEntry, error) { return u.adminDAO.List() }

// parseReason は理由の文字列を検証する(必須・文字数・制御文字なし)。
func parseReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	n := utf8.RuneCountInString(reason)
	if n < minReasonRunes || n > maxReasonRunes {
		return "", invalid("reason", fmt.Sprintf("理由を%d〜%d文字で入力してください。", minReasonRunes, maxReasonRunes))
	}
	for _, r := range reason {
		if unicode.IsControl(r) {
			return "", invalid("reason", "理由に使用できない文字が含まれています。")
		}
	}
	return reason, nil
}

func (u *adminUsecase) ChangeRoles(actorID uint, changes []RoleChangeInput) (string, error) {
	if len(changes) == 0 || len(changes) > maxRoleChanges {
		return "", invalid("changes", "変更する内容がありません。")
	}
	seen := map[uint]bool{}
	var apply []dao.RoleChange
	var parts []string
	for _, ch := range changes {
		if ch.UserID == 0 || seen[ch.UserID] {
			return "", invalid("changes", "変更の指定が正しくありません。")
		}
		seen[ch.UserID] = true
		if ch.UserID == actorID {
			return "", ErrChangeSelf
		}
		if ch.Role != "" && !model.IsValidAdminRole(ch.Role) {
			return "", invalid("role", "権限の指定が正しくありません。")
		}
		target, err := u.userDAO.Find(ch.UserID)
		if err != nil {
			return "", err
		}
		if target == nil {
			return "", ErrUserNotFound
		}
		if ch.Role != "" && (target.DeletedAt != nil || target.IsSuspended()) {
			return "", invalid("user_id", "退会・停止中のユーザーには、管理者権限を付与できません。")
		}
		before, err := u.adminDAO.GetRole(ch.UserID)
		if err != nil {
			return "", err
		}
		if before == ch.Role {
			continue // 変わらないものは反映しない
		}
		// 一般のユーザーが管理者になるとき(before が空)は、未売却の出品をすべて取り消す。
		// 管理者は出品・購入・いいねができないため(管理運用者と管理閲覧者の入れ替えでは、取り消さない)。
		apply = append(apply, dao.RoleChange{UserID: ch.UserID, Role: ch.Role, CancelListings: before == "" && ch.Role != ""})
		parts = append(parts, fmt.Sprintf("user=%d %s→%s", ch.UserID, roleLabel(before), roleLabel(ch.Role)))
	}
	if len(apply) == 0 {
		return "", invalid("changes", "変更された内容がありません。")
	}
	cancelled, err := u.adminDAO.ApplyRoleChanges(apply, actorID)
	if err != nil {
		if err == dao.ErrLastOperator {
			return "", ErrLastOperator
		}
		return "", err
	}
	// 権限を外した人は、管理画面のセッションもすぐ失効させる(権限はリクエストごとにも確認しているが、念のため)
	if u.sessions != nil {
		for _, ch := range apply {
			if ch.Role == "" {
				if err := u.sessions.RevokeUserSessions(ch.UserID); err != nil {
					log.Printf("[admin] failed to revoke sessions of user %d: %v", ch.UserID, err)
				}
			}
		}
	}
	summary := "権限変更: " + strings.Join(parts, ", ")
	if cancelled > 0 {
		summary += fmt.Sprintf(" / 出品を取り消し: %d件", cancelled)
	}
	return summary, nil
}

func roleLabel(role string) string {
	switch role {
	case model.RoleOperator:
		return "operator"
	case model.RoleViewer:
		return "viewer"
	}
	return "none"
}

func (u *adminUsecase) SearchUsers(raw RawAdminUserSearch, page, limit int) ([]dao.AdminUserRow, int64, error) {
	search, err := ParseAdminUserSearch(raw)
	if err != nil {
		return nil, 0, err
	}
	page, limit = clampPage(page, limit)
	return u.userDAO.Search(search, page, limit)
}

func userStatusOf(user *model.User) string {
	switch {
	case user.DeletedAt != nil:
		return dao.AdminStatusWithdrawn
	case user.IsSuspended():
		return dao.AdminStatusSuspended
	}
	return dao.AdminStatusActive
}

func (u *adminUsecase) GetUser(id uint) (*AdminUserDetail, error) {
	user, err := u.userDAO.Find(id)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotFound
	}
	role, err := u.adminDAO.GetRole(id)
	if err != nil {
		return nil, err
	}
	stats, err := u.userDAO.Stats(id)
	if err != nil {
		return nil, err
	}
	return &AdminUserDetail{
		ID: user.ID, Username: string(user.Username), Email: string(user.Email), Name: string(user.Name), Furigana: string(user.Furigana),
		Age: int(user.Age), Address: string(user.Address), AvatarURL: user.AvatarURL, Status: userStatusOf(user), Role: role,
		CreatedAt: user.CreatedAt, LastLoginAt: user.LastLoginAt, LastActiveAt: user.LastActiveAt, Stats: *stats,
	}, nil
}

func (u *adminUsecase) ApplyUserChange(ctx context.Context, actorID, targetID uint, in UserChangeInput) (*UserChangeResult, error) {
	reason, err := parseReason(in.Reason)
	if err != nil {
		return nil, err
	}
	if in.Status != "" && in.Status != dao.AdminStatusActive && in.Status != dao.AdminStatusSuspended && in.Status != dao.AdminStatusWithdrawn {
		return nil, invalid("status", "利用ステータスが正しくありません。")
	}
	if targetID == actorID {
		return nil, ErrChangeSelf
	}
	target, err := u.userDAO.Find(targetID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, ErrUserNotFound
	}
	if role, err := u.adminDAO.GetRole(targetID); err != nil {
		return nil, err
	} else if role != "" {
		return nil, ErrTargetIsAdmin
	}

	current := userStatusOf(target)
	desired := in.Status
	if desired == "" {
		desired = current
	}
	if desired == current && !in.SendPasswordReset {
		return nil, invalid("status", "変更された内容がありません。")
	}
	if desired == dao.AdminStatusSuspended && current == dao.AdminStatusWithdrawn {
		return nil, invalid("status", "退会中のアカウントは、先に「利用中」に戻してから停止してください。")
	}
	if in.SendPasswordReset {
		if desired != dao.AdminStatusActive {
			return nil, invalid("send_password_reset", "パスワード再設定は、利用中のアカウントにだけ行えます。")
		}
		if !u.mailEnabled {
			return nil, ErrMailNotConfigured
		}
		hasPassword, err := u.identity.HasPassword(ctx, target.FirebaseUID)
		if err != nil {
			return nil, err
		}
		if !hasPassword {
			return nil, ErrNoPasswordProvider
		}
	}

	// アカウントの状態の変更: 先にFirebase(ログインの可否)、次にDB。DBが失敗したらFirebaseを元に戻す。
	if desired != current {
		disable := desired != dao.AdminStatusActive
		if err := u.identity.SetDisabled(ctx, target.FirebaseUID, disable); err != nil {
			return nil, err
		}
		var dbErr error
		switch desired {
		case dao.AdminStatusSuspended:
			dbErr = u.userDAO.SetStatus(targetID, model.UserStatusSuspended)
		case dao.AdminStatusWithdrawn:
			dbErr = u.userDAO.Withdraw(targetID)
		case dao.AdminStatusActive:
			if current == dao.AdminStatusWithdrawn {
				dbErr = u.userDAO.Reinstate(targetID)
			}
			if dbErr == nil {
				dbErr = u.userDAO.SetStatus(targetID, model.UserStatusActive)
			}
		}
		if dbErr != nil {
			if rollbackErr := u.identity.SetDisabled(ctx, target.FirebaseUID, current != dao.AdminStatusActive); rollbackErr != nil {
				log.Printf("[admin] failed to roll back identity state for user %d: %v", targetID, rollbackErr)
			}
			return nil, dbErr
		}
	}

	result := &UserChangeResult{Status: desired}
	if in.SendPasswordReset {
		link, err := u.identity.PasswordResetLink(ctx, string(target.Email))
		if err != nil {
			return nil, err
		}
		body := "パスワード再設定のご案内です。\n\n以下のリンクから、新しいパスワードを設定してください。\n" + link +
			"\n\nこのメールに心当たりがない場合は、リンクを開かずに破棄してください。\n" +
			"このメールは送信専用です。返信しても届きません。"
		if err := u.outbox.Enqueue([]model.EmailOutbox{{
			ToEmail: target.Email, Subject: "【" + u.siteName + "】パスワード再設定のご案内", Body: body, Kind: "password_reset",
		}}); err != nil {
			return nil, err
		}
		result.PasswordResetQueued = true
	}

	parts := []string{fmt.Sprintf("user=%d", targetID)}
	if desired != current {
		parts = append(parts, fmt.Sprintf("状態 %s→%s", current, desired))
	}
	if result.PasswordResetQueued {
		parts = append(parts, "パスワード再設定メールを送信")
	}
	parts = append(parts, "理由: "+reason)
	result.Summary = strings.Join(parts, " / ")
	return result, nil
}

func (u *adminUsecase) SearchActivities(userID *uint, raw RawActivitySearch, page, limit int) ([]dao.ActivityRow, int64, error) {
	search, err := ParseActivitySearch(raw, userID != nil)
	if err != nil {
		return nil, 0, err
	}
	search.UserID = userID
	page, limit = clampPage(page, limit)
	return u.activityDAO.Search(search, page, limit)
}

func (u *adminUsecase) RevealMessage(actorID, targetUserID, messageID uint, reason string) (*RevealedMessage, error) {
	reason, err := parseReason(reason)
	if err != nil {
		return nil, err
	}
	msg, err := u.activityDAO.FindMessage(messageID)
	if err != nil {
		return nil, err
	}
	// 指定のユーザーが送った・受け取ったメッセージだけ(他のユーザーの会話を、URLのIDを変えて見られないように)
	if msg == nil || (msg.SenderID != targetUserID && msg.ReceiverID != targetUserID) {
		return nil, ErrMessageNotFound
	}
	return &RevealedMessage{
		ID: msg.ID, SenderID: msg.SenderID, ReceiverID: msg.ReceiverID, ProductID: msg.ProductID,
		Content: msg.Content, CreatedAt: msg.CreatedAt,
		Summary: fmt.Sprintf("message=%d user=%d 理由: %s", msg.ID, targetUserID, reason),
	}, nil
}
