package usecase

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"hackathon-backend/dao"
	"hackathon-backend/model"
)

const (
	maxAdminKeywords = 5
	adminPageLimit   = 50
	// 日時の絞り込みの入力形式(<input type="datetime-local"> の値。日本時間として扱う)
	searchDateTimeLayout = "2006-01-02T15:04"
)

// RawActivitySearch は、操作ログ・利用履歴の検索条件(HTTPクエリの文字列のまま)。
type RawActivitySearch struct {
	Keyword  string // keyword: 空白区切りで複数(すべてを含む)
	Exclude  string // exclude: 空白区切りで複数
	Category string // category: カンマ区切りで複数
	Username string // username: 操作したユーザー名(全ユーザーのログのみ)
	From     string // from: YYYY-MM-DDTHH:MM(日本時間)
	To       string // to: YYYY-MM-DDTHH:MM(日本時間。その分を含む)
	Sort     string // sort: time | category | user
	Order    string // order: asc | desc
}

// RawAdminUserSearch は、ユーザー検索の条件。
type RawAdminUserSearch struct {
	Keyword string // keyword: ユーザー名・メール・名前(空白区切りで複数)
	Exclude string // exclude
	Status  string // status: active,suspended,withdrawn のカンマ区切り
	From    string // from: 登録日 YYYY-MM-DD(日本時間)
	To      string // to: 登録日 YYYY-MM-DD(その日を含む)
	Sort    string // sort: created_at | username | last_login_at
	Order   string // order: asc | desc
}

// splitTerms は空白(全角含む)区切りの語を、検証して返す。重複は除く。
func splitTerms(field, label, value string, max int) ([]string, error) {
	var terms []string
	seen := map[string]bool{}
	for _, word := range strings.FieldsFunc(value, unicode.IsSpace) {
		term, err := parseSearchTerm(field, label, word)
		if err != nil {
			return nil, err
		}
		if term == "" || seen[term] {
			continue
		}
		seen[term] = true
		terms = append(terms, term)
	}
	if len(terms) > max {
		return nil, invalid(field, label+"は"+strconv.Itoa(max)+"個までです。")
	}
	return terms, nil
}

func parseSortOrder(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "desc":
		return "desc", nil
	case "asc":
		return "asc", nil
	}
	return "", invalid("order", "並べ替えの順序が不正です。")
}

func parseDateTime(field, label, value string, inclusiveEnd bool) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(searchDateTimeLayout, value, jst)
	if err != nil {
		return nil, invalid(field, label+"はYYYY-MM-DDTHH:MMの形式で入力してください。")
	}
	if inclusiveEnd {
		t = t.Add(time.Minute) // 「その分を含む」ため、翌分の直前までを範囲にする
	}
	return &t, nil
}

// ParseActivitySearch は操作ログ・利用履歴の検索条件を検証する。
// キーワードだけ・カテゴリだけでも使える(未指定の項目は絞り込まない)。userScoped が true のときは、ユーザー名での絞り込みを無視する。
func ParseActivitySearch(raw RawActivitySearch, userScoped bool) (dao.ActivitySearch, error) {
	s := dao.ActivitySearch{Sort: "time", Order: "desc"}
	var err error
	if s.Keywords, err = splitTerms("keyword", "検索キーワード", raw.Keyword, maxAdminKeywords); err != nil {
		return s, err
	}
	if s.Exclude, err = splitTerms("exclude", "除外キーワード", raw.Exclude, maxAdminKeywords); err != nil {
		return s, err
	}
	seen := map[string]bool{}
	for _, c := range strings.Split(raw.Category, ",") {
		c = strings.TrimSpace(c)
		if c == "" || seen[c] {
			continue
		}
		if !model.IsValidActivityCategory(c) {
			return s, invalid("category", "アクティビティカテゴリが不正です。")
		}
		seen[c] = true
		s.Categories = append(s.Categories, c)
	}
	if !userScoped {
		if s.Username, err = parseSearchTerm("username", "ユーザー名", raw.Username); err != nil {
			return s, err
		}
	}
	if s.From, err = parseDateTime("from", "ログの時刻(から)", raw.From, false); err != nil {
		return s, err
	}
	if s.To, err = parseDateTime("to", "ログの時刻(まで)", raw.To, true); err != nil {
		return s, err
	}
	if s.From != nil && s.To != nil && !s.From.Before(*s.To) {
		return s, invalid("to", "ログの時刻は、開始より後の時刻を指定してください。")
	}
	switch strings.TrimSpace(raw.Sort) {
	case "", "time":
	case "category":
		s.Sort = "category"
	case "user":
		if !userScoped {
			s.Sort = "user"
		}
	default:
		return s, invalid("sort", "並べ替えの項目が不正です。")
	}
	if s.Order, err = parseSortOrder(raw.Order); err != nil {
		return s, err
	}
	return s, nil
}

// ParseAdminUserSearch はユーザー検索の条件を検証する。
func ParseAdminUserSearch(raw RawAdminUserSearch) (dao.AdminUserSearch, error) {
	s := dao.AdminUserSearch{Sort: "created_at", Order: "desc"}
	var err error
	if s.Keywords, err = splitTerms("keyword", "検索キーワード", raw.Keyword, maxAdminKeywords); err != nil {
		return s, err
	}
	if s.Exclude, err = splitTerms("exclude", "除外キーワード", raw.Exclude, maxAdminKeywords); err != nil {
		return s, err
	}
	for _, v := range strings.Split(raw.Status, ",") {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if v != dao.AdminStatusActive && v != dao.AdminStatusSuspended && v != dao.AdminStatusWithdrawn {
			return s, invalid("status", "利用ステータスが不正です。")
		}
		s.Statuses = append(s.Statuses, v)
	}
	if s.From, err = parseSearchDate("from", "登録日(から)", raw.From); err != nil {
		return s, err
	}
	if to, err := parseSearchDate("to", "登録日(まで)", raw.To); err != nil {
		return s, err
	} else if to != nil {
		end := to.AddDate(0, 0, 1)
		s.To = &end
	}
	switch strings.TrimSpace(raw.Sort) {
	case "", "created_at":
	case "username", "last_login_at":
		s.Sort = strings.TrimSpace(raw.Sort)
	default:
		return s, invalid("sort", "並べ替えの項目が不正です。")
	}
	if s.Order, err = parseSortOrder(raw.Order); err != nil {
		return s, err
	}
	return s, nil
}

// clampPage は page / limit を範囲内に丸める。
func clampPage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > adminPageLimit {
		limit = 20
	}
	return page, limit
}
