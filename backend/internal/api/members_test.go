package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"midr/backend/internal/domain"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
)

type testIdentity struct{ cookie, csrf string }

func memberFixture(t *testing.T) (*sql.DB, http.Handler, testIdentity) {
	t.Helper()
	database, _ := accountFixture(t, &fixtureLimits{remaining: 50})
	identity := repository.NewIdentity(database)
	accounts, err := service.NewAccountService(identity, &fixtureLimits{remaining: 50})
	if err != nil {
		t.Fatal(err)
	}
	router := NewPlatformRouter(nil, &Platform{Accounts: accounts, Members: &service.MemberService{Store: identity}})
	cookie, csrf := logIn(t, router, "owner@example.test", accountTestPassword)
	return database, router, testIdentity{cookie, csrf}
}

func requestAs(router http.Handler, identity testIdentity, method, path, body string) *httptest.ResponseRecorder {
	return accountRequest(router, method, path, body, identity.cookie, identity.csrf)
}

func expectStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d: %s", response.Code, status, response.Body.String())
	}
}

func tokenFromLink(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	expectStatus(t, response, http.StatusCreated)
	var link domain.ActionLink
	if err := json.Unmarshal(response.Body.Bytes(), &link); err != nil || !strings.HasPrefix(link.ActionURL, accountTestOrigin+"/") || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid action link response")
	}
	_, token, found := strings.Cut(link.ActionURL, "#token=")
	if !found || token == "" {
		t.Fatal("missing token fragment")
	}
	return token
}

func issueInvitation(t *testing.T, router http.Handler, actor testIdentity, email string) string {
	t.Helper()
	return tokenFromLink(t, requestAs(router, actor, "POST", "/admin/invitations", `{"email":"`+email+`"}`))
}

func consumeInvitation(router http.Handler, token string) *httptest.ResponseRecorder {
	return requestAs(router, testIdentity{}, "POST", "/auth/accept-invitation", `{"token":"`+token+`","display_name":"Fixture Member","password":"`+accountTestPassword+`"}`)
}

func consumeReset(router http.Handler, token string) *httptest.ResponseRecorder {
	return requestAs(router, testIdentity{}, "POST", "/auth/reset-password", `{"token":"`+token+`","new_password":"replacement fixture passphrase"}`)
}

func createMember(t *testing.T, database *sql.DB, router http.Handler, actor testIdentity, email string) string {
	t.Helper()
	token := issueInvitation(t, router, actor, email)
	expectStatus(t, consumeInvitation(router, token), http.StatusNoContent)
	return memberID(t, database, email)
}

func memberID(t *testing.T, database *sql.DB, email string) string {
	t.Helper()
	var member string
	if err := database.QueryRowContext(t.Context(), `SELECT id FROM accounts WHERE normalized_email = $1`, email).Scan(&member); err != nil {
		t.Fatal(err)
	}
	return member
}

func TestMemberTokenLifecycle(t *testing.T) {
	database, router, owner := memberFixture(t)
	const email = "invited@example.test"
	old := issueInvitation(t, router, owner, email)
	latest := issueInvitation(t, router, owner, email)
	expectStatus(t, consumeInvitation(router, old), http.StatusGone)
	assertRace(t, http.StatusGone, func(_ int) int { return consumeInvitation(router, latest).Code })
	id := memberID(t, database, email)
	memberCookie, _ := logIn(t, router, email, accountTestPassword)
	oldReset := tokenFromLink(t, requestAs(router, owner, "POST", "/admin/members/"+id+"/reset", ""))
	latestReset := tokenFromLink(t, requestAs(router, owner, "POST", "/admin/members/"+id+"/reset", ""))
	expectStatus(t, consumeReset(router, oldReset), http.StatusGone)
	assertRace(t, http.StatusGone, func(_ int) int { return consumeReset(router, latestReset).Code })
	expectStatus(t, requestAs(router, testIdentity{cookie: memberCookie}, "GET", "/me", ""), http.StatusUnauthorized)
	logIn(t, router, email, "replacement fixture passphrase")
	list := requestAs(router, owner, "GET", "/admin/invitations", "")
	expectStatus(t, list, http.StatusOK)
	for _, expected := range []string{`"state":"accepted"`, `"state":"revoked"`} {
		if !strings.Contains(list.Body.String(), expected) {
			t.Fatalf("missing %s", expected)
		}
	}
	for _, forbidden := range []string{old, latest, "action_url", "token_digest"} {
		if strings.Contains(list.Body.String(), forbidden) {
			t.Fatal("invitation list exposed sensitive fields")
		}
	}
}

func TestMemberAccessMatrix(t *testing.T) {
	database, router, owner := memberFixture(t)
	adminID := createMember(t, database, router, owner, "admin@example.test")
	member := createMember(t, database, router, owner, "member@example.test")
	otherOrganization := addForeignMember(t, database)
	memberCookie, memberCSRF := logIn(t, router, "member@example.test", accountTestPassword)
	expectStatus(t, requestAs(router, testIdentity{memberCookie, memberCSRF}, "GET", "/admin/members", ""), http.StatusForbidden)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+adminID+"/role", `{"role":"admin"}`), http.StatusOK)
	adminCookie, adminCSRF := logIn(t, router, "admin@example.test", accountTestPassword)
	admin := testIdentity{adminCookie, adminCSRF}
	expectStatus(t, requestAs(router, admin, "PUT", "/admin/members/"+member+"/role", `{"role":"admin"}`), http.StatusForbidden)
	expectStatus(t, requestAs(router, admin, "GET", "/admin/members/"+otherOrganization, ""), http.StatusNotFound)
	list := requestAs(router, admin, "GET", "/admin/members", "")
	expectStatus(t, list, http.StatusOK)
	if strings.Contains(list.Body.String(), otherOrganization) || !strings.Contains(list.Body.String(), member) {
		t.Fatal("member list returned an incorrect organization scope")
	}
}

func addForeignMember(t *testing.T, database *sql.DB) string {
	t.Helper()
	if _, err := database.ExecContext(t.Context(), `DROP INDEX organizations_singleton`); err != nil {
		t.Fatal(err)
	}
	var member string
	err := database.QueryRowContext(t.Context(), `WITH org AS (INSERT INTO organizations (name) VALUES ('Isolated') RETURNING id), account AS (INSERT INTO accounts (normalized_email, password_hash) VALUES ('foreign@example.test', 'fixture') RETURNING id) INSERT INTO memberships (org_id, account_id, display_name, role, state) SELECT org.id, account.id, 'Foreign', 'member', 'active' FROM org, account RETURNING account_id`).Scan(&member)
	if err != nil {
		t.Fatal(err)
	}
	return member
}

func TestMemberSuspendAndAudit(t *testing.T) {
	database, router, owner := memberFixture(t)
	const email = "suspend@example.test"
	id := createMember(t, database, router, owner, email)
	cookie, _ := logIn(t, router, email, accountTestPassword)
	token := tokenFromLink(t, requestAs(router, owner, "POST", "/admin/members/"+id+"/reset", ""))
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+id+"/state", `{"state":"disabled"}`), http.StatusOK)
	expectStatus(t, requestAs(router, testIdentity{cookie: cookie}, "GET", "/me", ""), http.StatusUnauthorized)
	expectStatus(t, consumeReset(router, token), http.StatusGone)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+id+"/state", `{"state":"active"}`), http.StatusOK)
	logIn(t, router, email, accountTestPassword)
	audit := requestAs(router, owner, "GET", "/admin/audit?action=member.state&target_id="+id, "")
	expectStatus(t, audit, http.StatusOK)
	if strings.Count(audit.Body.String(), `"action":"member.state"`) != 2 || strings.Contains(audit.Body.String(), token) || strings.Contains(audit.Body.String(), "password_hash") {
		t.Fatal("unexpected audit summary")
	}
}

func TestMemberOwnershipRace(t *testing.T) {
	database, router, owner := memberFixture(t)
	emails := []string{"first@example.test", "second@example.test"}
	targets := make([]string, len(emails))
	sessions := make([]testIdentity, len(emails))
	for index, email := range emails {
		targets[index] = createMember(t, database, router, owner, email)
		cookie, csrf := logIn(t, router, email, accountTestPassword)
		sessions[index] = testIdentity{cookie, csrf}
	}
	transfer := func(index int) int {
		return requestAs(router, owner, "POST", "/admin/ownership-transfer", `{"member_id":"`+targets[index]+`","current_password":"`+accountTestPassword+`"}`).Code
	}
	if _, err := database.ExecContext(t.Context(), `ALTER TABLE audit_events ADD CONSTRAINT reject_transfers CHECK (action != 'member.transfer_ownership')`); err != nil {
		t.Fatal(err)
	}
	if status := transfer(0); status != http.StatusServiceUnavailable {
		t.Fatalf("faulted transfer returned %d", status)
	}
	expectStatus(t, requestAs(router, owner, "GET", "/me", ""), http.StatusOK)
	expectStatus(t, requestAs(router, sessions[0], "GET", "/me", ""), http.StatusOK)
	if _, err := database.ExecContext(t.Context(), `ALTER TABLE audit_events DROP CONSTRAINT reject_transfers`); err != nil {
		t.Fatal(err)
	}
	assertRace(t, http.StatusUnauthorized, transfer)
	var newOwner string
	var ownerCount int
	if err := database.QueryRowContext(t.Context(), `SELECT account_id, count(*) OVER () FROM memberships WHERE role = 'owner' AND state = 'active'`).Scan(&newOwner, &ownerCount); err != nil || ownerCount != 1 {
		t.Fatalf("owner count = %d, error = %v", ownerCount, err)
	}
	if newOwner != targets[0] && newOwner != targets[1] {
		t.Fatal("ownership did not transfer to either target")
	}
	for index, target := range targets {
		status := http.StatusOK
		if target == newOwner {
			status = http.StatusUnauthorized
		}
		expectStatus(t, requestAs(router, sessions[index], "GET", "/me", ""), status)
	}
	expectStatus(t, requestAs(router, owner, "GET", "/me", ""), http.StatusUnauthorized)
}

func assertRace(t *testing.T, denied int, run func(int) int) {
	t.Helper()
	var calls sync.WaitGroup
	results := make(chan int, 2)
	for index := range 2 {
		calls.Go(func() { results <- run(index) })
	}
	calls.Wait()
	close(results)
	counts := make(map[int]int)
	for status := range results {
		counts[status]++
	}
	if counts[http.StatusNoContent] != 1 || counts[denied] != 1 {
		t.Fatalf("unexpected concurrent results: %v", counts)
	}
}
