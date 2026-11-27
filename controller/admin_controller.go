package controller

import (
	"net/http"

	"hackathon-backend/middleware"
	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

// AdminController は管理画面のAPI。ルートは AdminRequired(管理者のみ)の後ろに置き、
// 変更を伴うものは OperatorRequired(管理運用者のみ)も付ける。
// 管理画面の操作(閲覧を含む)は、AuditMiddleware がすべて操作ログに残す。
type AdminController struct {
	admin       usecase.AdminUsecase
	notices     usecase.NoticeUsecase
	maintenance *usecase.MaintenanceService
}

func NewAdminController(admin usecase.AdminUsecase, notices usecase.NoticeUsecase, maintenance *usecase.MaintenanceService) *AdminController {
	return &AdminController{admin: admin, notices: notices, maintenance: maintenance}
}

func list(c *gin.Context, items interface{}, total int64, page, limit int) {
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "limit": limit})
}

// auditDetail は、操作ログに残す内容(変更の内容・理由など)を設定する。リクエスト本文そのものは残さない。
func auditDetail(c *gin.Context, summary string) { c.Set(middleware.CtxKeyAuditDetail, summary) }

// Me は、ログイン中の管理者の権限を返す。
func (ctl *AdminController) Me(c *gin.Context) {
	id, _ := middleware.CurrentUserID(c)
	c.JSON(http.StatusOK, gin.H{"user_id": id, "role": middleware.CurrentAdminRole(c)})
}

// ListUsers は、ユーザー検索(キーワード・除外・利用ステータス・登録日・並べ替え)。
func (ctl *AdminController) ListUsers(c *gin.Context) {
	page, limit := parsePaging(c, 20)
	items, total, err := ctl.admin.SearchUsers(usecase.RawAdminUserSearch{
		Keyword: c.Query("keyword"), Exclude: c.Query("exclude"), Status: c.Query("status"),
		From: c.Query("from"), To: c.Query("to"), Sort: c.Query("sort"), Order: c.Query("order"),
	}, page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	list(c, items, total, page, limit)
}

func (ctl *AdminController) GetUser(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	detail, err := ctl.admin.GetUser(id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

func activityQuery(c *gin.Context) usecase.RawActivitySearch {
	return usecase.RawActivitySearch{
		Keyword: c.Query("keyword"), Exclude: c.Query("exclude"), Category: c.Query("category"),
		Username: c.Query("username"), From: c.Query("from"), To: c.Query("to"),
		Sort: c.Query("sort"), Order: c.Query("order"),
	}
}

// ListUserActivities は、1人のユーザーの利用履歴(操作・購入・売却・メッセージ)の検索。
func (ctl *AdminController) ListUserActivities(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	page, limit := parsePaging(c, 20)
	items, total, err := ctl.admin.SearchActivities(&id, activityQuery(c), page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	list(c, items, total, page, limit)
}

// ListLogs は、全ユーザーの操作ログの検索。
func (ctl *AdminController) ListLogs(c *gin.Context) {
	page, limit := parsePaging(c, 20)
	items, total, err := ctl.admin.SearchActivities(nil, activityQuery(c), page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	list(c, items, total, page, limit)
}

type revealRequest struct {
	Reason string `json:"reason"`
}

// RevealMessage は、メッセージの本文を、理由を記録したうえで返す(管理運用者のみ)。
func (ctl *AdminController) RevealMessage(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	userID, err1 := parseUintParam(c, "id")
	messageID, err2 := parseUintParam(c, "mid")
	if err1 != nil || err2 != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var req revealRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	msg, err := ctl.admin.RevealMessage(actor, userID, messageID, req.Reason)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	auditDetail(c, msg.Summary)
	c.JSON(http.StatusOK, msg)
}

// UpdateUser は、ユーザーのアカウント変更(停止・解除・退会・パスワード再設定メール)を、理由つきで反映する(管理運用者のみ)。
func (ctl *AdminController) UpdateUser(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	var req usecase.UserChangeInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	result, err := ctl.admin.ApplyUserChange(c.Request.Context(), actor, id, req)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	auditDetail(c, result.Summary)
	c.JSON(http.StatusOK, result)
}

func (ctl *AdminController) ListAdmins(c *gin.Context) {
	items, err := ctl.admin.ListAdmins()
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

type changeRolesRequest struct {
	Changes []usecase.RoleChangeInput `json:"changes"`
}

// ChangeRoles は、管理者権限の付与・変更・剥奪をまとめて反映する(管理運用者のみ)。
func (ctl *AdminController) ChangeRoles(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	var req changeRolesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	summary, err := ctl.admin.ChangeRoles(actor, req.Changes)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	auditDetail(c, summary)
	c.Status(http.StatusNoContent)
}

func (ctl *AdminController) ListNotices(c *gin.Context) {
	page, limit := parsePaging(c, 20)
	items, total, err := ctl.notices.ListAll(page, limit)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	list(c, items, total, page, limit)
}

// SendNotice は、お知らせの送信(特定のユーザー宛て・全ユーザー宛て)。管理運用者のみ。
func (ctl *AdminController) SendNotice(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	var req usecase.SendNoticeInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	result, err := ctl.notices.Send(actor, req)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	auditDetail(c, result.Summary)
	c.JSON(http.StatusCreated, result)
}

func (ctl *AdminController) GetMaintenance(c *gin.Context) {
	c.JSON(http.StatusOK, ctl.maintenance.State())
}

type maintenanceRequest struct {
	Enabled bool   `json:"enabled"`
	Message string `json:"message"`
}

// SetMaintenance は、メンテナンスモードの切り替え(管理運用者のみ)。
func (ctl *AdminController) SetMaintenance(c *gin.Context) {
	actor, _ := middleware.CurrentUserID(c)
	var req maintenanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "リクエストの形式が正しくありません。", "code": "VALIDATION_ERROR"})
		return
	}
	state, err := ctl.maintenance.Set(req.Enabled, req.Message, actor)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	if state.Enabled {
		auditDetail(c, "メンテナンスモード: ON")
	} else {
		auditDetail(c, "メンテナンスモード: OFF")
	}
	c.JSON(http.StatusOK, state)
}

// PublicMaintenance は、メンテナンス中かどうか(未ログインでも確認できる。フロントエンドの画面切り替え用)。
func (ctl *AdminController) PublicMaintenance(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, ctl.maintenance.State())
}
