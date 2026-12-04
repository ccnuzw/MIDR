package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgtype"

	"midr/backend/internal/domain"
	"midr/backend/internal/service"
)

const sessionCookie = "midr_session"
const sessionContext = "account-session"

type Platform struct {
	Accounts     *service.AccountService
	Members      *service.MemberService
	Models       *service.ModelService
	Media        *service.MediaService
	MediaTasks   *service.MediaTaskService
	Agent        *AgentPlatform
	PublicOrigin string
	TrustProxy   bool
}

func (platform *Platform) registerAccounts(routes *gin.RouterGroup) {
	routes.Use(func(request *gin.Context) {
		request.Header("Cache-Control", "no-store")
		request.Header("X-Request-ID", rand.Text())
		request.Next()
	})
	routes.POST("/auth/login", platform.login)
	routes.POST("/auth/logout", platform.logout)
	me := routes.Group("/me", platform.authorize)
	me.GET("", func(request *gin.Context) { accountResponse(request, currentSession(request)) })
	me.PATCH("", platform.patchProfile)
	me.POST("/password", platform.changePassword)
	me.GET("/sessions", platform.listSessions)
	me.DELETE("/sessions/:id", platform.revokeSession)
}

func (platform *Platform) authorize(request *gin.Context) {
	if request.Request.Method != http.MethodGet && request.Request.Method != http.MethodHead && !platform.sameOrigin(request) {
		reject(request, http.StatusForbidden, "CSRF_REJECTED", "Request origin is not allowed")
		return
	}
	token, _ := request.Cookie(sessionCookie)
	session, err := platform.Accounts.Resolve(request.Request.Context(), token)
	if err != nil {
		respondError(request, err)
		return
	}
	if request.Request.Method != http.MethodGet && request.Request.Method != http.MethodHead && !validCSRF(request, token) {
		reject(request, http.StatusForbidden, "CSRF_REJECTED", "Session CSRF token is invalid")
		return
	}
	request.Set(sessionContext, session)
	request.Next()
}

func currentSession(request *gin.Context) domain.Session {
	return request.MustGet(sessionContext).(domain.Session)
}

func validCSRF(request *gin.Context, token string) bool {
	return subtle.ConstantTimeCompare([]byte(service.CSRFToken(token)), []byte(request.GetHeader("X-CSRF-Token"))) == 1
}

func ValidPublicOrigin(origin string) bool {
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && parsed.User == nil && (parsed.Scheme == "https" || (parsed.Scheme == "http" && loopbackHost(parsed.Host))) && origin == parsed.Scheme+"://"+parsed.Host
}

func loopbackHost(host string) bool {
	name := (&url.URL{Host: host}).Hostname()
	address, err := netip.ParseAddr(name)
	return strings.EqualFold(name, "localhost") || (err == nil && address.IsLoopback())
}

func (platform *Platform) origin(request *gin.Context) string {
	if platform.PublicOrigin != "" {
		return platform.PublicOrigin
	}
	if request.Request.TLS != nil {
		return "https://" + request.Request.Host
	}
	if loopbackHost(request.Request.Host) {
		return "http://" + request.Request.Host
	}
	return ""
}

func (platform *Platform) sameOrigin(request *gin.Context) bool {
	value := platform.origin(request)
	return value != "" && request.GetHeader("Origin") == value
}

func (platform *Platform) setCookie(request *gin.Context, value string) {
	cookie := &http.Cookie{Name: sessionCookie, Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: !strings.HasPrefix(platform.origin(request), "http://"), MaxAge: 7 * 24 * 60 * 60}
	if value == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(request.Writer, cookie)
}

func (platform *Platform) loginSource(request *gin.Context) string {
	if platform.TrustProxy {
		if address, err := netip.ParseAddr(request.GetHeader("X-MIDR-Client-IP")); err == nil {
			return address.Unmap().String()
		}
	}
	host, _, err := net.SplitHostPort(request.Request.RemoteAddr)
	if err == nil {
		return host
	}
	return request.Request.RemoteAddr
}

func (platform *Platform) login(request *gin.Context) {
	if !platform.sameOrigin(request) {
		reject(request, http.StatusForbidden, "CSRF_REJECTED", "Request origin is not allowed")
		return
	}
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !readJSON(request, &input) {
		return
	}
	session, token, err := platform.Accounts.Login(request.Request.Context(), input.Email, input.Password, platform.loginSource(request))
	if err != nil {
		respondError(request, err)
		return
	}
	platform.setCookie(request, token)
	writeAccount(request, session.Account, token)
}

func (platform *Platform) logout(request *gin.Context) {
	if !platform.sameOrigin(request) {
		reject(request, http.StatusForbidden, "CSRF_REJECTED", "Request origin is not allowed")
		return
	}
	token, _ := request.Cookie(sessionCookie)
	ctx := request.Request.Context()
	session, err := platform.Accounts.Resolve(ctx, token)
	if err != nil && !errors.Is(err, domain.ErrUnauthenticated) {
		respondError(request, err)
		return
	}
	if err == nil {
		if !validCSRF(request, token) {
			reject(request, http.StatusForbidden, "CSRF_REJECTED", "Session CSRF token is invalid")
			return
		}
		if err := platform.Accounts.Store.RevokeSession(ctx, session, session.SessionID); err != nil {
			respondError(request, err)
			return
		}
	}
	platform.setCookie(request, "")
	request.Status(http.StatusNoContent)
}

func (platform *Platform) patchProfile(request *gin.Context) {
	var input struct {
		DisplayName string `json:"display_name"`
	}
	if !readJSON(request, &input) {
		return
	}
	session, err := platform.Accounts.UpdateProfile(request.Request.Context(), currentSession(request), input.DisplayName)
	if err != nil {
		respondError(request, err)
		return
	}
	accountResponse(request, session)
}

func (platform *Platform) changePassword(request *gin.Context) {
	var input struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if !readJSON(request, &input) {
		return
	}
	if err := platform.Accounts.UpdatePassword(request.Request.Context(), currentSession(request), input.Current, input.New); err != nil {
		respondError(request, err)
		return
	}
	platform.setCookie(request, "")
	request.Status(http.StatusNoContent)
}

func (platform *Platform) listSessions(request *gin.Context) {
	session := currentSession(request)
	limit, before, beforeID, ok := readPage(request, session.ID)
	if !ok {
		return
	}
	items, err := platform.Accounts.Store.ListSessions(request.Request.Context(), session, before, beforeID, limit+1)
	if err != nil {
		respondError(request, err)
		return
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = encodeCursor(session.ID, last.CreatedAt, last.ID)
	}
	request.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": next})
}

func (platform *Platform) revokeSession(request *gin.Context) {
	session, id := currentSession(request), request.Param("id")
	if err := platform.Accounts.Store.RevokeSession(request.Request.Context(), session, id); err != nil {
		respondError(request, err)
		return
	}
	if id == session.SessionID {
		platform.setCookie(request, "")
	}
	request.Status(http.StatusNoContent)
}

func accountResponse(request *gin.Context, session domain.Session) {
	token, _ := request.Cookie(sessionCookie)
	writeAccount(request, session.Account, token)
}

func writeAccount(request *gin.Context, account domain.Account, token string) {
	request.JSON(http.StatusOK, struct {
		domain.Account
		CSRF string `json:"csrf_token"`
	}{account, service.CSRFToken(token)})
}

func readJSON(request *gin.Context, payload any) bool {
	request.Request.Body = http.MaxBytesReader(request.Writer, request.Request.Body, 32*1024)
	decoder := json.NewDecoder(request.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(payload); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		respondError(request, domain.ErrInvalidInput)
		return false
	}
	return true
}

func readPage(request *gin.Context, scope string) (int, time.Time, string, bool) {
	limit, err := strconv.Atoi(request.DefaultQuery("limit", "20"))
	var when time.Time
	if err == nil && limit >= 1 && limit <= 100 {
		raw := request.Query("cursor")
		if raw == "" {
			return limit, when, "", true
		}
		if len(raw) <= 2048 {
			decoded, err := base64.RawURLEncoding.DecodeString(raw)
			parts := strings.Split(string(decoded), "\n")
			if err == nil && len(parts) == 3 && parts[0] == scope {
				when, err = time.Parse(time.RFC3339Nano, parts[1])
				var id pgtype.UUID
				if err == nil && id.Scan(parts[2]) == nil && id.Valid {
					return limit, when, parts[2], true
				}
			}
		}
	}
	respondError(request, domain.ErrInvalidInput)
	return 0, time.Time{}, "", false
}

func encodeCursor(scope string, when time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(scope + "\n" + when.UTC().Format(time.RFC3339Nano) + "\n" + id))
}

func respondError(request *gin.Context, err error) {
	var limited service.RateLimited
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		reject(request, http.StatusBadRequest, "INVALID_INPUT", "Invalid input")
	case errors.Is(err, domain.ErrInvalidCredentials):
		reject(request, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Credentials did not match")
	case errors.Is(err, domain.ErrUnauthenticated):
		reject(request, http.StatusUnauthorized, "UNAUTHENTICATED", "Sign in to continue")
	case errors.Is(err, domain.ErrNotFound):
		reject(request, http.StatusNotFound, "NOT_FOUND", "Resource not found")
	case errors.Is(err, domain.ErrForbidden):
		reject(request, http.StatusForbidden, "FORBIDDEN", "Access denied")
	case errors.Is(err, domain.ErrLinkExpired):
		reject(request, http.StatusGone, "LINK_EXPIRED", "This link is no longer valid")
	case errors.Is(err, domain.ErrUpstreamTimeout):
		reject(request, http.StatusGatewayTimeout, "UPSTREAM_TIMEOUT", "Model provider timed out")
	case errors.Is(err, domain.ErrUpstreamRateLimited):
		reject(request, http.StatusTooManyRequests, "UPSTREAM_RATE_LIMITED", "Model provider rate limited the request")
	case errors.Is(err, domain.ErrUpstreamRejected), errors.Is(err, domain.ErrUpstreamInvalidResponse):
		reject(request, http.StatusBadGateway, service.ModelErrorCode(err), "Model provider could not complete the request")
	case errors.Is(err, domain.ErrConflict):
		reject(request, http.StatusConflict, "CONFLICT", "Resource has changed")
	case errors.Is(err, domain.ErrMediaQueueFull):
		reject(request, http.StatusTooManyRequests, "MEDIA_QUEUE_FULL", "Too many active media tasks")
	case errors.As(err, &limited):
		request.Header("Retry-After", strconv.FormatInt(int64((limited.RetryAfter+time.Second-1)/time.Second), 10))
		reject(request, http.StatusTooManyRequests, "RATE_LIMITED", "Try again later")
	default:
		reject(request, http.StatusServiceUnavailable, "UNAVAILABLE", "Service unavailable")
	}
}

func reject(request *gin.Context, status int, code, message string) {
	request.AbortWithStatusJSON(status, gin.H{"code": code, "message": message, "request_id": request.Writer.Header().Get("X-Request-ID")})
}
