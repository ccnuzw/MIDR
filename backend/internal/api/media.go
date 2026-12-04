package api

import (
	"bytes"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"midr/backend/internal/domain"
)

func (platform *Platform) registerMedia(routes *gin.RouterGroup) {
	media := routes.Group("/media", platform.authorize)
	if platform.MediaTasks != nil {
		platform.registerMediaTasks(media)
	}
	media.GET("/models", func(request *gin.Context) {
		items, err := platform.Media.Options(request.Request.Context(), currentSession(request))
		if err != nil {
			respondError(request, err)
			return
		}
		request.JSON(http.StatusOK, gin.H{"items": items})
	})
	media.GET("/assets", func(request *gin.Context) {
		items, err := platform.Media.Store.ListMedia(request.Request.Context(), currentSession(request))
		if err != nil {
			respondError(request, err)
			return
		}
		request.JSON(http.StatusOK, gin.H{"items": items})
	})
	media.POST("/assets", platform.generateMedia)
	media.GET("/assets/:id/content", platform.mediaContent)
	media.DELETE("/assets/:id", func(request *gin.Context) {
		asset := request.Param("id")
		if !uuidText(asset) {
			respondError(request, domain.ErrNotFound)
			return
		}
		if err := platform.Media.Store.DeleteMedia(request.Request.Context(), currentSession(request), asset); err != nil {
			respondError(request, err)
			return
		}
		request.Status(http.StatusNoContent)
	})
}

func (platform *Platform) generateMedia(request *gin.Context) {
	var input struct {
		Alias  string `json:"model_alias"`
		Prompt string `json:"prompt"`
	}
	if !readJSON(request, &input) {
		return
	}
	asset, err := platform.Media.Generate(request.Request.Context(), currentSession(request), input.Alias, input.Prompt)
	if err != nil {
		respondError(request, err)
		return
	}
	request.JSON(http.StatusCreated, asset)
}

func (platform *Platform) mediaContent(request *gin.Context) {
	asset := request.Param("id")
	if !uuidText(asset) {
		respondError(request, domain.ErrNotFound)
		return
	}
	content, err := platform.Media.Store.ReadMedia(request.Request.Context(), currentSession(request), asset)
	if err != nil {
		respondError(request, err)
		return
	}
	extension := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "audio/mpeg": ".mp3", "video/mp4": ".mp4", "text/plain": ".txt"}[content.MIME]
	disposition := "inline"
	if request.Query("download") == "1" {
		disposition = "attachment"
	}
	filename := asset + extension
	request.Header("Content-Disposition", disposition+`; filename="`+filename+`"`)
	mime := content.MIME
	if mime == "text/plain" {
		mime += "; charset=utf-8"
	}
	request.Header("Content-Type", mime)
	request.Header("X-Content-Type-Options", "nosniff")
	request.Header("Cross-Origin-Resource-Policy", "same-origin")
	request.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(request.Writer, request.Request, filename, time.Time{}, bytes.NewReader(content.Bytes))
}
