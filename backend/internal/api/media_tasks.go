package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"midr/backend/internal/domain"
)

func (platform *Platform) registerMediaTasks(media *gin.RouterGroup) {
	media.GET("/task-models", func(request *gin.Context) {
		items, err := platform.MediaTasks.Options(request.Request.Context(), currentSession(request))
		if err != nil {
			respondError(request, err)
			return
		}
		request.JSON(http.StatusOK, gin.H{"items": items})
	})
	media.GET("/tasks", func(request *gin.Context) {
		items, err := platform.MediaTasks.Store.MediaTasks(request.Request.Context(), currentSession(request))
		if err != nil {
			respondError(request, err)
			return
		}
		request.JSON(http.StatusOK, gin.H{"items": items})
	})
	media.POST("/tasks", func(request *gin.Context) {
		var input struct {
			Alias  string `json:"model_alias"`
			Prompt string `json:"prompt"`
		}
		if !readJSON(request, &input) {
			return
		}
		task, err := platform.MediaTasks.Enqueue(request.Request.Context(), currentSession(request), input.Alias, input.Prompt, request.GetHeader("Idempotency-Key"))
		if err != nil {
			respondError(request, err)
			return
		}
		request.JSON(http.StatusAccepted, task)
	})
	media.GET("/tasks/:id", platform.taskStatus)
	media.POST("/tasks/:id/cancel", platform.taskStatus)
}

func (platform *Platform) taskStatus(request *gin.Context) {
	id := request.Param("id")
	if !uuidText(id) {
		respondError(request, domain.ErrNotFound)
		return
	}
	ctx, actor := request.Request.Context(), currentSession(request)
	var task domain.MediaTask
	var err error
	if request.Request.Method == http.MethodPost {
		task, err = platform.MediaTasks.Store.CancelMediaTask(ctx, actor, id)
	} else {
		task, err = platform.MediaTasks.Store.MediaTask(ctx, actor, id)
	}
	if err != nil {
		respondError(request, err)
		return
	}
	request.JSON(http.StatusOK, task)
}
