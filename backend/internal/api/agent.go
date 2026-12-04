package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"midr/backend/internal/domain"
	agentclient "midr/backend/internal/integrations/agent"
)

type AgentPlatform struct {
	Client       agentclient.Client
	InboundToken string
	Checks       map[string]Check
}

func uuidText(value string) bool {
	var parsed pgtype.UUID
	return parsed.Scan(value) == nil && parsed.Valid
}

func (platform *Platform) registerAgent(router *gin.Engine, routes *gin.RouterGroup) {
	agent := routes.Group("/agent", platform.authorize)
	agent.GET("/sessions", func(request *gin.Context) { platform.delegate(request, "/sessions", "limit,cursor", nil) })
	agent.POST("/sessions", func(request *gin.Context) {
		var input struct {
			Title string `json:"title"`
		}
		if readJSON(request, &input) {
			platform.delegate(request, "/sessions", "", input)
		}
	})
	agent.GET("/sessions/:id/events", func(request *gin.Context) { platform.delegateID(request, "/sessions/", "/events", "limit,after", nil) })
	agent.POST("/sessions/:id/runs", func(request *gin.Context) {
		var input struct {
			Alias   string `json:"model_alias"`
			Message string `json:"message"`
			Key     string `json:"idempotency_key"`
		}
		if !readJSON(request, &input) {
			return
		}
		input.Key = request.GetHeader("Idempotency-Key")
		if strings.TrimSpace(input.Key) == "" || len(input.Key) > 128 {
			respondError(request, domain.ErrInvalidInput)
			return
		}
		platform.delegateID(request, "/sessions/", "/runs", "", input)
	})
	agent.POST("/runs/:id/cancel", func(request *gin.Context) { platform.delegateID(request, "/runs/", "/cancel", "", nil) })
	routes.GET("/admin/agent/runs", platform.authorize, requireAdmin, platform.agentRunSummary)

	internal := router.Group("/internal/v1", platform.agentIdentity)
	internal.POST("/model/resolve", platform.resolveModel)
	internal.POST("/model/complete", platform.completeModel)
	internal.GET("/tools/service-status", platform.serviceStatus)
}

func agentPath(request *gin.Context, path, keys string) string {
	query := url.Values{}
	for key := range strings.SplitSeq(keys, ",") {
		if value := request.Query(key); key != "" && value != "" {
			query.Set(key, value)
		}
	}
	if encoded := query.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

func (platform *Platform) delegate(request *gin.Context, path, keys string, input any) {
	data, status, err := platform.Agent.Client.Call(request.Request.Context(), currentSession(request), requestID(request), request.Request.Method, agentPath(request, path, keys), input)
	if err != nil {
		respondError(request, err)
		return
	}
	request.Data(status, "application/json", data)
}

func (platform *Platform) delegateID(request *gin.Context, prefix, suffix, keys string, input any) {
	id := request.Param("id")
	if !uuidText(id) {
		respondError(request, domain.ErrNotFound)
		return
	}
	platform.delegate(request, prefix+url.PathEscape(id)+suffix, keys, input)
}

type agentSummaryItem struct {
	ID        string    `json:"id"`
	Alias     string    `json:"model_alias"`
	State     string    `json:"state"`
	Elapsed   *int64    `json:"elapsed_ms"`
	RequestID string    `json:"request_id"`
	CreatedAt time.Time `json:"created_at"`
}

func (platform *Platform) agentRunSummary(request *gin.Context) {
	data, _, err := platform.Agent.Client.Call(request.Request.Context(), currentSession(request), requestID(request), http.MethodGet, agentPath(request, "/admin/runs", "state,from,to,limit,cursor"), nil)
	if err != nil {
		if err == domain.ErrInvalidInput {
			respondError(request, err)
		} else {
			respondError(request, domain.ErrUnavailable)
		}
		return
	}
	var result struct {
		Items  []agentSummaryItem `json:"items"`
		Cursor *string            `json:"next_cursor"`
	}
	if json.Unmarshal(data, &result) != nil || result.Items == nil || result.Cursor == nil || len(result.Items) > 100 {
		respondError(request, domain.ErrUnavailable)
		return
	}
	for _, item := range result.Items {
		active := domain.Fits(item.State, "queued", "running")
		if !uuidText(item.ID) || item.Alias == "" || item.RequestID == "" || item.CreatedAt.IsZero() ||
			(!active && !domain.Fits(item.State, "succeeded", "failed", "cancelled")) || (active && item.Elapsed != nil) || (!active && (item.Elapsed == nil || *item.Elapsed < 0)) {
			respondError(request, domain.ErrUnavailable)
			return
		}
	}
	request.JSON(http.StatusOK, result)
}

func (platform *Platform) agentIdentity(request *gin.Context) {
	request.Header("Cache-Control", "no-store")
	request.Header("X-Request-ID", request.GetHeader("X-Request-ID"))
	token := platform.Agent.InboundToken
	if token == "" || subtle.ConstantTimeCompare([]byte(request.GetHeader("Authorization")), []byte("Bearer "+token)) != 1 {
		respondError(request, domain.ErrForbidden)
		return
	}
	org, account := request.GetHeader("X-MIDR-Organization"), request.GetHeader("X-MIDR-Account")
	version, err := strconv.ParseInt(request.GetHeader("X-MIDR-Auth-Version"), 10, 64)
	if !uuidText(org) || !uuidText(account) || err != nil || version < 1 || requestID(request) == "" || len(requestID(request)) > 128 {
		respondError(request, domain.ErrInvalidInput)
		return
	}
	request.Set(sessionContext, domain.Session{Account: domain.Account{ID: account, Organization: org, AuthVersion: version}})
	request.Next()
}

func (platform *Platform) resolveModel(request *gin.Context) {
	var input struct {
		Alias string `json:"model_alias"`
	}
	if !readJSON(request, &input) {
		return
	}
	if input.Alias == "" || len(input.Alias) > 80 {
		respondError(request, domain.ErrInvalidInput)
		return
	}
	snapshot, err := platform.Models.Store.ResolveModel(request.Request.Context(), currentSession(request), input.Alias)
	if err != nil {
		respondError(request, err)
		return
	}
	if platform.Models.Capability(snapshot.Channel.AdapterID) != "text" || !platform.Models.Adapters.Configured(snapshot.Channel) {
		respondError(request, domain.ErrConflict)
		return
	}
	request.JSON(http.StatusOK, gin.H{"snapshot_id": snapshot.ID})
}

func (platform *Platform) execution(request *gin.Context, id string) (agentclient.Execution, error) {
	if !uuidText(id) {
		return agentclient.Execution{}, domain.ErrInvalidInput
	}
	actor := currentSession(request)
	ctx := request.Request.Context()
	execution, err := platform.Agent.Client.Execution(ctx, actor, requestID(request), id)
	if err != nil {
		return execution, err
	}
	if execution.State != "running" || execution.AuthVersion != actor.AuthVersion {
		return execution, domain.ErrForbidden
	}
	allowed, err := platform.Models.Store.MemberAuthorized(ctx, actor.Organization, actor.ID, execution.AuthVersion)
	if err != nil {
		return execution, err
	}
	if !allowed {
		return execution, domain.ErrForbidden
	}
	return execution, nil
}

func (platform *Platform) completeModel(request *gin.Context) {
	var input struct {
		RunID     string               `json:"run_id"`
		Messages  []domain.TextMessage `json:"messages"`
		MaxTokens int                  `json:"max_output_tokens"`
	}
	if !readJSON(request, &input) {
		return
	}
	if len(input.Messages) < 1 || len(input.Messages) > 64 {
		respondError(request, domain.ErrInvalidInput)
		return
	}
	execution, err := platform.execution(request, input.RunID)
	if err != nil {
		respondError(request, err)
		return
	}
	ctx := request.Request.Context()
	snapshot, err := platform.Models.Store.Snapshot(ctx, currentSession(request).Organization, execution.Snapshot)
	if err != nil {
		respondError(request, err)
		return
	}
	if input.MaxTokens == 0 {
		input.MaxTokens = snapshot.MaxOutputTokens
	}
	if platform.Models.Capability(snapshot.Channel.AdapterID) != "text" {
		respondError(request, domain.ErrConflict)
		return
	}
	result, err := platform.Models.Adapters.Complete(ctx, snapshot, input.Messages, input.MaxTokens)
	if err != nil {
		respondError(request, err)
		return
	}
	if utf8.RuneCountInString(result.Text) > 8000 {
		respondError(request, domain.ErrUpstreamInvalidResponse)
		return
	}
	request.JSON(http.StatusOK, result)
}

func (platform *Platform) serviceStatus(request *gin.Context) {
	if _, err := platform.execution(request, request.Query("run_id")); err != nil {
		respondError(request, err)
		return
	}
	states := make(map[string]string)
	for name, check := range platform.Agent.Checks {
		ctx, cancel := context.WithTimeout(request.Request.Context(), 2*time.Second)
		err := check(ctx)
		cancel()
		if err == nil {
			states[name] = "ok"
		} else {
			states[name] = "unavailable"
		}
	}
	request.JSON(http.StatusOK, gin.H{"services": states})
}
