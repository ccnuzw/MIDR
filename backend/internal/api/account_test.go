package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"midr/backend/internal/domain"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
	"midr/backend/internal/testdb"
	"midr/backend/migrations"
)

const accountTestOrigin = "https://midr.example.test"
const accountTestPassword = "local synthetic passphrase"

func TestAccountBootstrap(t *testing.T) {
	_, router := accountFixture(t, &fixtureLimits{remaining: 20})
	response := accountRequest(router, "POST", "/auth/login", `{"email":"owner@example.test","password":"`+accountTestPassword+`"}`, "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("login returned %d: %s", response.Code, response.Body.String())
	}
	var account map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &account); err != nil || account["email"] != "owner@example.test" || account["role"] != "owner" || account["csrf_token"] == "" {
		t.Fatalf("unexpected account response (%v): %s", err, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Domain != "" || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("login did not return the expected host-only, secure session cookie")
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("login response can be cached")
	}
	get := accountRequest(router, "GET", "/me", "", cookies[0].Name+"="+cookies[0].Value, "")
	if get.Code != http.StatusOK || !bytes.Contains(get.Body.Bytes(), []byte(account["csrf_token"])) {
		t.Fatalf("session could not access the current account: %d %s", get.Code, get.Body.String())
	}
}

type fixtureLimits struct{ remaining int }

func (limiter *fixtureLimits) CheckLogin(context.Context, string, string) (time.Duration, error) {
	if limiter.remaining == 0 {
		return time.Minute, nil
	}
	limiter.remaining--
	return 0, nil
}

func accountFixture(t *testing.T, limiter service.LoginLimiter) (*sql.DB, http.Handler) {
	t.Helper()
	database := testdb.Open(t)
	if err := migrations.Apply(t.Context(), database); err != nil {
		t.Fatal(err)
	}
	store := repository.NewIdentity(database)
	if err := service.Bootstrap(t.Context(), store, "MIDR", "owner@example.test", accountTestPassword); err != nil {
		t.Fatal(err)
	}
	accounts, err := service.NewAccountService(store, limiter)
	if err != nil {
		t.Fatal(err)
	}
	return database, NewPlatformRouter(nil, &Platform{Accounts: accounts})
}

func TestAccountLoginGuard(t *testing.T) {
	_, router := accountFixture(t, &fixtureLimits{remaining: 3})
	for _, email := range []string{"nobody@example.test", "owner@example.test"} {
		response := accountRequest(router, "POST", "/auth/login", loginJSON(email, "long wrong password"), "", "")
		if response.Code != http.StatusUnauthorized || !bytes.Contains(response.Body.Bytes(), []byte(`"code":"INVALID_CREDENTIALS"`)) {
			t.Fatalf("unexpected credential rejection: %d %s", response.Code, response.Body.String())
		}
	}
	cookie, csrf := logIn(t, router, "owner@example.test", accountTestPassword)
	if response := accountRequest(router, "POST", "/auth/login", loginJSON("owner@example.test", accountTestPassword), "", ""); response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != "60" {
		t.Fatalf("expected login rate limit: %d %s", response.Code, response.Body.String())
	}
	request := httptest.NewRequest("PATCH", accountTestOrigin+"/api/v1/me", strings.NewReader(`{"display_name":"Injected"}`))
	request.Header.Set("Origin", "https://other.example.test")
	request.Header.Set("Cookie", cookie)
	request.Header.Set("X-CSRF-Token", csrf)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected origin rejection: %d %s", response.Code, response.Body.String())
	}
	if response := accountRequest(router, "PATCH", "/me", `{"display_name":"Injected"}`, cookie, ""); response.Code != http.StatusForbidden {
		t.Fatalf("expected CSRF token rejection: %d %s", response.Code, response.Body.String())
	}
	if response := accountRequest(router, "GET", "/me", "", cookie, ""); response.Code != http.StatusOK || bytes.Contains(response.Body.Bytes(), []byte("Injected")) {
		t.Fatalf("member display name changed: %d %s", response.Code, response.Body.String())
	}
}

func TestAccountSessions(t *testing.T) {
	database, router := accountFixture(t, &fixtureLimits{remaining: 10})
	hash, err := domain.HashPassword(accountTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(t.Context(), `WITH account AS (INSERT INTO accounts (normalized_email, password_hash) VALUES ('other@example.test', $1) RETURNING id) INSERT INTO memberships (org_id, account_id, display_name, role, state) SELECT organizations.id, account.id, 'Other', 'member', 'active' FROM organizations, account`, hash); err != nil {
		t.Fatal(err)
	}
	cookie, csrf := logIn(t, router, "owner@example.test", accountTestPassword)
	otherDevice, _ := logIn(t, router, "owner@example.test", accountTestPassword)
	secondAccount, _ := logIn(t, router, "other@example.test", accountTestPassword)
	if response := accountRequest(router, "PATCH", "/me", `{"display_name":" Test Owner "}`, cookie, csrf); response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"display_name":"Test Owner"`)) {
		t.Fatalf("profile update failed: %d %s", response.Code, response.Body.String())
	}
	first := sessionPage(t, router, cookie, "/me/sessions?limit=1")
	second := sessionPage(t, router, cookie, "/me/sessions?cursor="+first.Cursor)
	if len(first.Items) != 1 || len(second.Items) != 1 || first.Items[0].ID == second.Items[0].ID || first.Items[0].Current == second.Items[0].Current {
		t.Fatalf("unexpected session pages: %+v %+v", first, second)
	}
	foreign := sessionPage(t, router, secondAccount, "/me/sessions")
	if response := accountRequest(router, "DELETE", "/me/sessions/"+foreign.Items[0].ID, "", cookie, csrf); response.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke returned %d", response.Code)
	}
	for _, item := range append(first.Items, second.Items...) {
		if !item.Current {
			if response := accountRequest(router, "DELETE", "/me/sessions/"+item.ID, "", cookie, csrf); response.Code != http.StatusNoContent {
				t.Fatalf("session revoke returned %d", response.Code)
			}
		}
	}
	if response := accountRequest(router, "POST", "/auth/logout", "", cookie, csrf); response.Code != http.StatusNoContent {
		t.Fatalf("logout returned %d", response.Code)
	}
	for _, revoked := range []string{cookie, otherDevice} {
		if response := accountRequest(router, "GET", "/me", "", revoked, ""); response.Code != http.StatusUnauthorized {
			t.Fatalf("revoked session returned %d", response.Code)
		}
	}
	if response := accountRequest(router, "GET", "/me", "", secondAccount, ""); response.Code != http.StatusOK {
		t.Fatalf("other account session returned %d", response.Code)
	}
}

func TestAccountExpiryAndPassword(t *testing.T) {
	database, router := accountFixture(t, &fixtureLimits{remaining: 20})
	for _, expression := range []string{"last_seen_at = now() - interval '31 minutes'", "expires_at = now() - interval '1 second'"} {
		expired, _ := logIn(t, router, "owner@example.test", accountTestPassword)
		if _, err := database.ExecContext(t.Context(), `UPDATE login_sessions SET `+expression); err != nil {
			t.Fatal(err)
		}
		if response := accountRequest(router, "GET", "/me", "", expired, ""); response.Code != http.StatusUnauthorized {
			t.Fatalf("expired session returned %d", response.Code)
		}
	}
	cookie, csrf := logIn(t, router, "owner@example.test", accountTestPassword)
	otherDevice, _ := logIn(t, router, "owner@example.test", accountTestPassword)
	const replacement = "replacement passphrase for fixture"
	if response := accountRequest(router, "POST", "/me/password", `{"current_password":"`+accountTestPassword+`","new_password":"`+replacement+`"}`, cookie, csrf); response.Code != http.StatusNoContent {
		t.Fatalf("password change returned %d: %s", response.Code, response.Body.String())
	}
	for _, revoked := range []string{cookie, otherDevice} {
		if response := accountRequest(router, "GET", "/me", "", revoked, ""); response.Code != http.StatusUnauthorized {
			t.Fatalf("session after password change returned %d", response.Code)
		}
	}
	if response := accountRequest(router, "POST", "/auth/login", loginJSON("owner@example.test", accountTestPassword), "", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("old password returned %d", response.Code)
	}
	logIn(t, router, "owner@example.test", replacement)
}

type accountSessionPage struct {
	Items  []domain.SessionInfo `json:"items"`
	Cursor string               `json:"next_cursor"`
}

func sessionPage(t *testing.T, router http.Handler, cookie, path string) accountSessionPage {
	t.Helper()
	response := accountRequest(router, "GET", path, "", cookie, "")
	var page accountSessionPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != http.StatusOK || len(page.Items) == 0 {
		t.Fatalf("session list returned %d: %s", response.Code, response.Body.String())
	}
	return page
}

func loginJSON(email, password string) string {
	data, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return string(data)
}

func logIn(t *testing.T, router http.Handler, email, password string) (string, string) {
	t.Helper()
	response := accountRequest(router, "POST", "/auth/login", loginJSON(email, password), "", "")
	cookies := response.Result().Cookies()
	var account map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &account); err != nil || response.Code != http.StatusOK || len(cookies) != 1 || account["csrf_token"] == "" {
		t.Fatalf("login returned %d: %s", response.Code, response.Body.String())
	}
	return cookies[0].Name + "=" + cookies[0].Value, account["csrf_token"]
}

func accountRequest(router http.Handler, method, path, body, cookie, csrf string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, accountTestOrigin+"/api/v1"+path, strings.NewReader(body))
	request.Header.Set("Origin", accountTestOrigin)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cookie", cookie)
	request.Header.Set("X-CSRF-Token", csrf)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
