package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"midr/backend/internal/domain"
)

func (platform *Platform) registerMembers(routes *gin.RouterGroup) {
	admin := routes.Group("/admin", platform.authorize, requireAdmin)
	admin.GET("/members", platform.membersList)
	admin.GET("/members/:id", platform.memberDetail)
	admin.PATCH("/members/:id", platform.changeMember("display_name"))
	admin.PUT("/members/:id/state", platform.changeMember("state"))
	admin.PUT("/members/:id/role", platform.changeMember("role"))
	admin.POST("/members/:id/reset", platform.issueLink(true))
	admin.GET("/invitations", platform.invitationsList)
	admin.POST("/invitations", platform.issueLink(false))
	admin.DELETE("/invitations/:id", platform.revokeInvitation)
	admin.POST("/ownership-transfer", platform.transferOwnership)
	admin.GET("/audit", platform.auditList)
	routes.POST("/auth/accept-invitation", platform.consumeLink(false))
	routes.POST("/auth/reset-password", platform.consumeLink(true))
}

func requireAdmin(request *gin.Context) {
	if !domain.IsAdmin(currentSession(request).Role) {
		respondAdminError(request, domain.ErrForbidden)
		return
	}
	request.Next()
}

func requestID(request *gin.Context) string { return request.Writer.Header().Get("X-Request-ID") }

func respondAdminError(request *gin.Context, err error) {
	if errors.Is(err, domain.ErrForbidden) {
		actor := currentSession(request)
		slog.Warn("administrative permission denied", "request_id", requestID(request), "organization_id", actor.Organization, "actor_id", actor.ID, "method", request.Request.Method, "route", request.FullPath())
	}
	respondError(request, err)
}

func filterTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, value)
}

func adminFilter(request *gin.Context, group string) (domain.MemberFilter, string, bool) {
	actor := currentSession(request)
	filter := domain.MemberFilter{}
	switch group {
	case "members":
		filter.Query = strings.TrimSpace(request.Query("q"))
		filter.State = request.Query("state")
		filter.Role = request.Query("role")
		if !domain.Fits(filter.Role, "", "owner", "admin", "member") || !domain.Fits(filter.State, "", "active", "disabled") {
			respondError(request, domain.ErrInvalidInput)
			return filter, "", false
		}
	case "invitations":
		filter.Query = strings.TrimSpace(request.Query("q"))
		filter.State = request.Query("state")
		if !domain.Fits(filter.State, "", "pending", "accepted", "revoked", "expired") {
			respondError(request, domain.ErrInvalidInput)
			return filter, "", false
		}
	case "audit":
		filter.Action = request.Query("action")
		filter.TargetID = request.Query("target_id")
		from, fromError := filterTime(request.Query("from"))
		to, toError := filterTime(request.Query("to"))
		if fromError != nil || toError != nil || (!to.IsZero() && from.After(to)) || len(filter.Action) > 100 || len(filter.TargetID) > 100 {
			respondError(request, domain.ErrInvalidInput)
			return filter, "", false
		}
		filter.From, filter.To = from, to
	}
	if len(filter.Query) > 254 || strings.ContainsRune(filter.Query, 0) {
		respondError(request, domain.ErrInvalidInput)
		return filter, "", false
	}
	scope := strings.Join([]string{actor.Organization, group, filter.Query, filter.Role, filter.State, filter.Action, filter.TargetID, filter.From.UTC().Format(time.RFC3339Nano), filter.To.UTC().Format(time.RFC3339Nano)}, "\x00")
	limit, before, id, ok := readPage(request, scope)
	filter.Limit, filter.Before, filter.BeforeID = limit+1, before, id
	return filter, scope, ok
}

func writePage[Item any](request *gin.Context, items []Item, limit int, scope string, position func(Item) (time.Time, string)) {
	next := ""
	if len(items) > limit {
		items = items[:limit]
		when, id := position(items[limit-1])
		next = encodeCursor(scope, when, id)
	}
	request.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": next})
}

func (platform *Platform) membersList(request *gin.Context) {
	filter, scope, ok := adminFilter(request, "members")
	if !ok {
		return
	}
	items, err := platform.Members.Store.Members(request.Request.Context(), currentSession(request), filter)
	if err != nil {
		respondAdminError(request, err)
		return
	}
	writePage(request, items, filter.Limit-1, scope, func(item domain.Member) (time.Time, string) { return item.UpdatedAt, item.ID })
}

func (platform *Platform) memberDetail(request *gin.Context) {
	member, err := platform.Members.Store.Member(request.Request.Context(), currentSession(request), request.Param("id"))
	if err != nil {
		respondAdminError(request, err)
		return
	}
	request.JSON(http.StatusOK, member)
}

func (platform *Platform) invitationsList(request *gin.Context) {
	filter, scope, ok := adminFilter(request, "invitations")
	if !ok {
		return
	}
	items, err := platform.Members.Store.Invitations(request.Request.Context(), currentSession(request), filter)
	if err != nil {
		respondAdminError(request, err)
		return
	}
	writePage(request, items, filter.Limit-1, scope, func(item domain.Invitation) (time.Time, string) { return item.CreatedAt, item.ID })
}

func (platform *Platform) auditList(request *gin.Context) {
	filter, scope, ok := adminFilter(request, "audit")
	if !ok {
		return
	}
	items, err := platform.Members.Store.Audit(request.Request.Context(), currentSession(request), filter)
	if err != nil {
		respondAdminError(request, err)
		return
	}
	writePage(request, items, filter.Limit-1, scope, func(item domain.AuditEvent) (time.Time, string) { return item.CreatedAt, item.ID })
}

func (platform *Platform) changeMember(operation string) gin.HandlerFunc {
	return func(request *gin.Context) {
		input := map[string]string{}
		if !readJSON(request, &input) {
			return
		}
		value, found := input[operation]
		if !found || len(input) != 1 {
			respondError(request, domain.ErrInvalidInput)
			return
		}
		valid := true
		switch operation {
		case "display_name":
			var err error
			value, err = domain.CleanDisplayName(value)
			valid = err == nil
		case "role":
			valid = domain.Fits(value, "admin", "member")
		case "state":
			valid = domain.Fits(value, "active", "disabled")
		}
		if !valid {
			respondError(request, domain.ErrInvalidInput)
			return
		}
		member, err := platform.Members.Store.ChangeMember(request.Request.Context(), currentSession(request), request.Param("id"), operation, value, requestID(request))
		if err != nil {
			respondAdminError(request, err)
			return
		}
		request.JSON(http.StatusOK, member)
	}
}

func (platform *Platform) issueLink(reset bool) gin.HandlerFunc {
	return func(request *gin.Context) {
		value := request.Param("id")
		if !reset {
			var input struct {
				Email string `json:"email"`
			}
			if !readJSON(request, &input) {
				return
			}
			value = input.Email
		}
		link, err := platform.Members.Issue(request.Request.Context(), currentSession(request), value, platform.origin(request), requestID(request), reset)
		if err != nil {
			respondAdminError(request, err)
			return
		}
		request.JSON(http.StatusCreated, link)
	}
}

func (platform *Platform) revokeInvitation(request *gin.Context) {
	if err := platform.Members.Store.RevokeInvitation(request.Request.Context(), currentSession(request), request.Param("id"), requestID(request)); err != nil {
		respondAdminError(request, err)
		return
	}
	request.Status(http.StatusNoContent)
}

func (platform *Platform) transferOwnership(request *gin.Context) {
	var input struct {
		MemberID string `json:"member_id"`
		Password string `json:"current_password"`
	}
	if !readJSON(request, &input) {
		return
	}
	if input.MemberID == "" {
		respondError(request, domain.ErrInvalidInput)
		return
	}
	if err := platform.Members.Transfer(request.Request.Context(), currentSession(request), input.MemberID, input.Password, requestID(request)); err != nil {
		respondAdminError(request, err)
		return
	}
	platform.setCookie(request, "")
	request.Status(http.StatusNoContent)
}

func (platform *Platform) consumeLink(reset bool) gin.HandlerFunc {
	return func(request *gin.Context) {
		if !platform.sameOrigin(request) {
			reject(request, http.StatusForbidden, "CSRF_REJECTED", "Request origin is not allowed")
			return
		}
		var token, displayName, password string
		if reset {
			var input struct {
				Token       string `json:"token"`
				NewPassword string `json:"new_password"`
			}
			if !readJSON(request, &input) {
				return
			}
			token, password = input.Token, input.NewPassword
		} else {
			var input struct {
				Token       string `json:"token"`
				DisplayName string `json:"display_name"`
				Password    string `json:"password"`
			}
			if !readJSON(request, &input) {
				return
			}
			token, displayName, password = input.Token, input.DisplayName, input.Password
		}
		if err := platform.Members.Consume(request.Request.Context(), token, displayName, password, requestID(request), reset); err != nil {
			respondError(request, err)
			return
		}
		platform.setCookie(request, "")
		request.Status(http.StatusNoContent)
	}
}
