package usecase

import (
	"fmt"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"hackathon-backend/dao"
	"hackathon-backend/model"
	"hackathon-backend/secure"
	"hackathon-backend/util"
)

const (
	maxNoticeTitleRunes = 60
	maxNoticeBodyRunes  = 2000
	emailBatchSize      = 500
)

// SendNoticeInput は運営からのお知らせの内容。
type SendNoticeInput struct {
	Title     string `json:"title"`
	Body      string `json:"body"`
	Target    string `json:"target"`  // "all"(全ユーザー)| "user"(特定のユーザー)
	UserID    uint   `json:"user_id"` // target が user のとき
	SendEmail bool   `json:"send_email"`
}

// SendNoticeResult は送信の結果。Summary は操作ログに残す内容。
type SendNoticeResult struct {
	NoticeID     uint   `json:"notice_id"`
	EmailsQueued int    `json:"emails_queued"`
	Summary      string `json:"-"`
}

type NoticeUsecase interface {
	// 利用者向け
	ListMine(userID uint, page, limit int) ([]dao.UserNotice, int64, error)
	CountUnread(userID uint) (int64, error)
	MarkRead(userID, noticeID uint) error
	MarkAllRead(userID uint) error
	// 管理者向け
	Send(actorID uint, in SendNoticeInput) (*SendNoticeResult, error)
	ListAll(page, limit int) ([]dao.AdminNotice, int64, error)
}

type noticeUsecase struct {
	noticeDAO   dao.NoticeDAO
	userDAO     dao.UserDAO
	adminUsers  dao.AdminUserDAO
	outbox      dao.OutboxDAO
	mailEnabled bool
	siteName    string
	siteURL     string
}

func NewNoticeUsecase(noticeDAO dao.NoticeDAO, userDAO dao.UserDAO, adminUsers dao.AdminUserDAO,
	outbox dao.OutboxDAO, mailEnabled bool, siteURL string) NoticeUsecase {
	return &noticeUsecase{noticeDAO: noticeDAO, userDAO: userDAO, adminUsers: adminUsers, outbox: outbox,
		mailEnabled: mailEnabled, siteName: "フリマアプリ", siteURL: strings.TrimRight(siteURL, "/")}
}

func (u *noticeUsecase) registeredAt(userID uint) (*model.User, error) {
	user, err := u.userDAO.FindByID(userID)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, ErrUserNotFound
	}
	return user, nil
}

func (u *noticeUsecase) ListMine(userID uint, page, limit int) ([]dao.UserNotice, int64, error) {
	user, err := u.registeredAt(userID)
	if err != nil {
		return nil, 0, err
	}
	page, limit = clampPage(page, limit)
	return u.noticeDAO.ListForUser(userID, user.CreatedAt, page, limit)
}

func (u *noticeUsecase) CountUnread(userID uint) (int64, error) {
	user, err := u.registeredAt(userID)
	if err != nil {
		return 0, err
	}
	return u.noticeDAO.CountUnread(userID, user.CreatedAt)
}

func (u *noticeUsecase) MarkRead(userID, noticeID uint) error {
	user, err := u.registeredAt(userID)
	if err != nil {
		return err
	}
	_, err = u.noticeDAO.MarkRead(userID, user.CreatedAt, noticeID)
	return err
}

func (u *noticeUsecase) MarkAllRead(userID uint) error {
	user, err := u.registeredAt(userID)
	if err != nil {
		return err
	}
	return u.noticeDAO.MarkAllRead(userID, user.CreatedAt)
}

// validateNoticeText は件名・本文の長さと文字を検証する。本文は改行(\n)を許す。
func validateNoticeText(field, label, value string, max int, multiline bool) (string, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	n := utf8.RuneCountInString(value)
	if n == 0 || n > max {
		return "", invalid(field, fmt.Sprintf("%sは1〜%d文字で入力してください。", label, max))
	}
	for _, r := range value {
		if r == '\n' && multiline {
			continue
		}
		if unicode.IsControl(r) {
			return "", invalid(field, label+"に使用できない文字が含まれています。")
		}
	}
	return value, nil
}

func (u *noticeUsecase) Send(actorID uint, in SendNoticeInput) (*SendNoticeResult, error) {
	title, err := validateNoticeText("title", "タイトル", in.Title, maxNoticeTitleRunes, false)
	if err != nil {
		return nil, err
	}
	body, err := validateNoticeText("body", "本文", in.Body, maxNoticeBodyRunes, true)
	if err != nil {
		return nil, err
	}
	if in.Target != model.NoticeTargetAll && in.Target != model.NoticeTargetUser {
		return nil, invalid("target", "宛先の指定が正しくありません。")
	}
	if in.SendEmail && !u.mailEnabled {
		return nil, ErrMailNotConfigured
	}

	notice := &model.Notice{
		// 他の文字列と同じく、HTMLエスケープして保存する(画面では decodeEscaped して、テキストとして表示する)
		Title: util.SanitizeText(title), Body: util.SanitizeText(body),
		TargetType: in.Target, CreatedBy: actorID, SendEmail: in.SendEmail,
	}
	var singleEmail string
	if in.Target == model.NoticeTargetUser {
		target, err := u.adminUsers.Find(in.UserID)
		if err != nil {
			return nil, err
		}
		if target == nil {
			return nil, ErrNoticeTargetNotFound
		}
		if target.DeletedAt != nil {
			return nil, invalid("user_id", "宛先のユーザーは退会済みです。")
		}
		notice.TargetUserID = &target.ID
		singleEmail = string(target.Email)
	}
	if err := u.noticeDAO.Create(notice); err != nil {
		return nil, err
	}

	result := &SendNoticeResult{NoticeID: notice.ID}
	if in.SendEmail {
		subject := "【" + u.siteName + "】" + html.UnescapeString(notice.Title)
		text := u.emailBody(body)
		if in.Target == model.NoticeTargetUser {
			if err := u.outbox.Enqueue([]model.EmailOutbox{{ToEmail: secure.Text(singleEmail), Subject: subject, Body: text, Kind: "notice"}}); err != nil {
				return nil, err
			}
			result.EmailsQueued = 1
		} else {
			var after uint
			for {
				users, err := u.adminUsers.ListActiveEmails(after, emailBatchSize)
				if err != nil {
					return nil, err
				}
				if len(users) == 0 {
					break
				}
				rows := make([]model.EmailOutbox, 0, len(users))
				for _, usr := range users {
					rows = append(rows, model.EmailOutbox{ToEmail: usr.Email, Subject: subject, Body: text, Kind: "notice"})
					after = usr.ID
				}
				if err := u.outbox.Enqueue(rows); err != nil {
					return nil, err
				}
				result.EmailsQueued += len(rows)
			}
		}
	}

	target := "all"
	if in.Target == model.NoticeTargetUser {
		target = fmt.Sprintf("user=%d", in.UserID)
	}
	result.Summary = fmt.Sprintf("notice=%d 宛先=%s メール=%d通 タイトル: %s", notice.ID, target, result.EmailsQueued, title)
	return result, nil
}

// emailBody はお知らせのメール本文(プレーンテキスト)。送信専用であることを書き添える。
func (u *noticeUsecase) emailBody(body string) string {
	var b strings.Builder
	b.WriteString(body)
	b.WriteString("\n\n----------------------------------------\n")
	if u.siteURL != "" {
		b.WriteString("お知らせは、アプリのメッセージ画面からも確認できます。\n" + u.siteURL + "/messages\n")
	}
	b.WriteString("このメールは送信専用です。返信しても届きません。\n")
	return b.String()
}

func (u *noticeUsecase) ListAll(page, limit int) ([]dao.AdminNotice, int64, error) {
	page, limit = clampPage(page, limit)
	return u.noticeDAO.ListAll(page, limit)
}
