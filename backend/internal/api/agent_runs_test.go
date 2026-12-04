package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"midr/backend/internal/integrations/agent"
	"midr/backend/internal/integrations/llm"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
)

func TestAgentRunSummary(t *testing.T) {
	database, _ := accountFixture(t, &fixtureLimits{remaining: 20})
	identity := repository.NewIdentity(database)
	accounts, err := service.NewAccountService(identity, &fixtureLimits{remaining: 20})
	if err != nil {
		t.Fatal(err)
	}
	registry, err := llm.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := database.QueryRowContext(t.Context(), `SELECT id FROM organizations`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	const runID = "12345678-1234-4123-8123-123456789abc"
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("X-MIDR-Organization") != org || request.Header.Get("Authorization") != "Bearer fixture-token" {
			response.WriteHeader(403)
			return
		}
		fmt.Fprintf(response, `{"items":[{"id":%q,"model_alias":"fixture","state":"succeeded","elapsed_ms":5,"request_id":"request","created_at":"2026-12-04T00:00:00Z","message":"private-fixture-message"}],"next_cursor":""}`, runID)
	}))
	defer upstream.Close()
	platform := &Platform{Accounts: accounts, Members: &service.MemberService{Store: identity}, Models: &service.ModelService{Store: identity, Adapters: registry}, Agent: &AgentPlatform{Client: agent.Client{URL: upstream.URL, Token: "fixture-token"}}}
	router := NewPlatformRouter(nil, platform)
	cookie, csrf := logIn(t, router, "owner@example.test", accountTestPassword)
	owner := testIdentity{cookie, csrf}
	createMember(t, database, router, owner, "member@example.test")
	response := requestAs(router, owner, "GET", "/admin/agent/runs", "")
	expectStatus(t, response, 200)
	if !strings.Contains(response.Body.String(), runID) || strings.Contains(response.Body.String(), "private-fixture-message") {
		t.Fatal("unexpected summary projection")
	}
	memberCookie, memberCSRF := logIn(t, router, "member@example.test", accountTestPassword)
	expectStatus(t, requestAs(router, testIdentity{memberCookie, memberCSRF}, "GET", "/admin/agent/runs", ""), 403)
	upstream.Close()
	expectStatus(t, requestAs(router, owner, "GET", "/admin/agent/runs", ""), 503)
}

func TestAgentExecutionAuthorization(t *testing.T) {
	database, router, owner := memberFixture(t)
	memberID := createMember(t, database, router, owner, "run-member@example.test")
	identity := repository.NewIdentity(database)
	registry, err := llm.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := database.QueryRowContext(t.Context(), `SELECT id FROM organizations`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	const runID = "12345678-1234-4123-8123-123456789abc"
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(response, `{"state":"running","snapshot_id":"original","auth_version":1}`)
	}))
	defer upstream.Close()
	accounts, err := service.NewAccountService(identity, &fixtureLimits{remaining: 20})
	if err != nil {
		t.Fatal(err)
	}
	private := NewPlatformRouter(nil, &Platform{Accounts: accounts, Models: &service.ModelService{Store: identity, Adapters: registry}, Agent: &AgentPlatform{Client: agent.Client{URL: upstream.URL, Token: "go-fixture"}, InboundToken: "agent-fixture"}})
	check := func(expected int) {
		request := httptest.NewRequest("GET", "/internal/v1/tools/service-status?run_id="+runID, nil)
		request.Header.Set("Authorization", "Bearer agent-fixture")
		request.Header.Set("X-Request-ID", "fixture-request")
		request.Header.Set("X-MIDR-Organization", org)
		request.Header.Set("X-MIDR-Account", memberID)
		request.Header.Set("X-MIDR-Auth-Version", "1")
		response := httptest.NewRecorder()
		private.ServeHTTP(response, request)
		expectStatus(t, response, expected)
	}
	check(200)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+memberID+"/state", `{"state":"disabled"}`), 200)
	check(403)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+memberID+"/state", `{"state":"active"}`), 200)
	check(403)
}
