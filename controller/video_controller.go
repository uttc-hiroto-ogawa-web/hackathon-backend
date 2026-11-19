package controller

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"time"

	"hackathon-backend/usecase"

	"github.com/gin-gonic/gin"
)

type VideoController struct {
	videoUsecase usecase.VideoUsecase
}

func NewVideoController(u usecase.VideoUsecase) *VideoController {
	return &VideoController{videoUsecase: u}
}

// ShortenVideo は、アップロードされた動画をAIで10秒に短縮する(multipart/form-data)。
//
//	title(必須) / image(必須: 商品画像) / video(必須) / draft_id(追加の依頼のときだけ。前回の応答の draft_id)
//
// クライアントが送るファイル名・Content-Type は使わない(動画の種類は中身で判定する)。
func (ctl *VideoController) ShortenVideo(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	image, err := readUploadedImage(c)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	data, err := readUploadedVideo(c)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	result, err := ctl.videoUsecase.ShortenVideo(c.Request.Context(), userID, usecase.ShortenVideoInput{
		DraftID: c.PostForm("draft_id"),
		Title:   c.PostForm("title"),
		Image:   image,
		Video:   data,
	})
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// readUploadedVideo はフォームの "video" ファイルを読み込む(サイズ上限つき)。
func readUploadedVideo(c *gin.Context) ([]byte, error) {
	header, err := c.FormFile("video")
	if err != nil {
		return nil, &usecase.ValidationError{Field: "video", Message: "動画を選択してください。"}
	}
	if header.Size > usecase.MaxVideoBytes {
		return nil, &usecase.ValidationError{Field: "video", Message: "動画は50MB以下にしてください。"}
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, usecase.MaxVideoBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > usecase.MaxVideoBytes {
		return nil, &usecase.ValidationError{Field: "video", Message: "動画は50MB以下にしてください。"}
	}
	return data, nil
}

// GetDraftClip は、出品前のプレビュー用に、本人の短縮動画を返す。
func (ctl *VideoController) GetDraftClip(c *gin.Context) {
	userID, ok := requireUserID(c)
	if !ok {
		return
	}
	draft, err := ctl.videoUsecase.GetDraftClip(c.Request.Context(), userID, c.Param("id"))
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	serveVideo(c, draft.Data, draft.UpdatedAt, "private, no-store")
}

// GetProductVideo は、出品済み商品の短縮動画を返す(<video src>から読み込まれる公開API。商品詳細ページだけが参照する)。
func (ctl *VideoController) GetProductVideo(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	v, err := ctl.videoUsecase.GetProductVideo(c.Request.Context(), id)
	if err != nil {
		writeUsecaseError(c, err)
		return
	}
	serveVideo(c, v.Data, v.CreatedAt, "public, max-age=3600")
}

// serveVideo は動画を返す。Rangeリクエスト(シーク・iOSでの再生に必須)に対応する。
// Content-Type は、保存時に自分で作ったMP4であることを前提に固定する(保存データのMIMEは信用しない)。
func serveVideo(c *gin.Context, data []byte, modTime time.Time, cacheControl string) {
	c.Header("Content-Type", "video/mp4")
	c.Header("Content-Disposition", "inline")
	c.Header("Cache-Control", cacheControl)
	c.Header("Content-Length", strconv.Itoa(len(data))) // ServeContent が Range の場合は上書きする
	http.ServeContent(c.Writer, c.Request, "", modTime, bytes.NewReader(data))
}
