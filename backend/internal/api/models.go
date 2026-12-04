package api

import (
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"midr/backend/internal/domain"
)

func (platform *Platform) registerModels(routes *gin.RouterGroup) {
	admin := routes.Group("/admin", platform.authorize, requireAdmin)
	admin.GET("/adapters", func(request *gin.Context) {
		request.JSON(http.StatusOK, gin.H{"items": platform.Models.Adapters.Catalog(), "next_cursor": ""})
	})
	admin.GET("/channels", func(request *gin.Context) {
		items, err := platform.Models.Store.Channels(request.Request.Context(), currentSession(request).Organization)
		if err != nil {
			respondError(request, err)
			return
		}
		for index := range items {
			items[index].Configured = platform.Models.Adapters.Configured(items[index])
		}
		request.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": ""})
	})
	admin.GET("/models", func(request *gin.Context) {
		items, err := platform.Models.Store.Models(request.Request.Context(), currentSession(request).Organization)
		if err != nil {
			respondError(request, err)
			return
		}
		request.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": ""})
	})
	admin.POST("/channels", requireOwner, platform.createChannel)
	admin.PUT("/channels/:key/state", requireOwner, platform.channelState)
	admin.POST("/models", requireOwner, platform.createModel)
	admin.POST("/models/:id/test", requireOwner, platform.testModel)
	admin.PUT("/models/:alias/active", requireOwner, platform.activateModel)
	routes.GET("/agent/models", platform.authorize, func(request *gin.Context) {
		items, err := platform.Models.Store.Options(request.Request.Context(), currentSession(request).Organization)
		if err != nil {
			respondError(request, err)
			return
		}
		items = slices.DeleteFunc(items, func(item domain.ModelOption) bool {
			return platform.Models.Capability(item.AdapterID) != "text"
		})
		request.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": ""})
	})
}

func requireOwner(request *gin.Context) {
	if currentSession(request).Role != "owner" {
		respondAdminError(request, domain.ErrForbidden)
		return
	}
	request.Next()
}

func (platform *Platform) createChannel(request *gin.Context) {
	var input struct {
		Key            string `json:"key"`
		AdapterID      string `json:"adapter_id"`
		AdapterVersion string `json:"adapter_version"`
		EndpointRef    string `json:"endpoint_ref"`
		CredentialRef  string `json:"credential_ref"`
		TimeoutMS      int    `json:"timeout_ms"`
	}
	if !readJSON(request, &input) {
		return
	}
	channel, err := platform.Models.CreateChannel(request.Request.Context(), currentSession(request), domain.Channel{
		Key: input.Key, AdapterID: input.AdapterID, AdapterVersion: input.AdapterVersion, EndpointRef: input.EndpointRef, CredentialRef: input.CredentialRef, TimeoutMS: input.TimeoutMS,
	}, requestID(request))
	if err != nil {
		respondAdminError(request, err)
		return
	}
	request.JSON(http.StatusCreated, channel)
}

func (platform *Platform) channelState(request *gin.Context) {
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if !readJSON(request, &input) {
		return
	}
	if input.Enabled == nil {
		respondError(request, domain.ErrInvalidInput)
		return
	}
	key := request.Param("key")
	if err := platform.Models.Store.ChannelState(request.Request.Context(), currentSession(request), key, *input.Enabled, requestID(request)); err != nil {
		respondAdminError(request, err)
		return
	}
	request.JSON(http.StatusOK, gin.H{"key": key, "enabled": *input.Enabled})
}

func (platform *Platform) createModel(request *gin.Context) {
	var input struct {
		Alias             string `json:"alias"`
		ChannelRevisionID string `json:"channel_revision_id"`
		UpstreamModel     string `json:"upstream_model"`
		MaxOutputTokens   int    `json:"max_output_tokens"`
	}
	if !readJSON(request, &input) {
		return
	}
	model, err := platform.Models.CreateModel(request.Request.Context(), currentSession(request), domain.Model{
		Alias: input.Alias, ChannelRevisionID: input.ChannelRevisionID, UpstreamModel: input.UpstreamModel, MaxOutputTokens: input.MaxOutputTokens,
	}, requestID(request))
	if err != nil {
		respondAdminError(request, err)
		return
	}
	request.JSON(http.StatusCreated, model)
}

func (platform *Platform) testModel(request *gin.Context) {
	result, err := platform.Models.Test(request.Request.Context(), currentSession(request), request.Param("id"), requestID(request))
	if err != nil {
		respondAdminError(request, err)
		return
	}
	request.JSON(http.StatusOK, result)
}

func (platform *Platform) activateModel(request *gin.Context) {
	var input map[string]*string
	if !readJSON(request, &input) {
		return
	}
	revision, hasRevision := input["revision_id"]
	expected, hasExpected := input["expected_revision_id"]
	if !hasRevision || !hasExpected || len(input) != 2 || (revision != nil && *revision == "") || (expected != nil && *expected == "") {
		respondError(request, domain.ErrInvalidInput)
		return
	}
	alias := request.Param("alias")
	if err := platform.Models.Store.ActivateModel(request.Request.Context(), currentSession(request), alias, stringValue(revision), stringValue(expected), requestID(request)); err != nil {
		respondAdminError(request, err)
		return
	}
	request.JSON(http.StatusOK, gin.H{"alias": alias, "revision_id": revision})
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
