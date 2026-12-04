package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"midr/backend/internal/domain"
	"midr/backend/internal/integrations/llm"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
)

func TestModelRevision(t *testing.T) {
	registry, err := llm.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, store, router, owner, actor := modelFixture(t, registry)
	channel := createChannelFixture(t, router, owner, `{"key":"fixture","adapter_id":"mock","adapter_version":"1.0.0","timeout_ms":1000}`)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/channels/fixture/state", `{"enabled":true}`), 200)
	first := createModelFixture(t, router, owner, channel.ID)
	second := createModelFixture(t, router, owner, channel.ID)
	activate := func(id, expected string, want int) {
		expectStatus(t, requestAs(router, owner, "PUT", "/admin/models/fixture/active", `{"revision_id":"`+id+`","expected_revision_id":`+expected+`}`), want)
	}
	activate(first.ID, "null", 409)
	expectStatus(t, requestAs(router, owner, "POST", "/admin/models/"+first.ID+"/test", ""), 200)
	activate(first.ID, "null", 200)
	saved, err := store.ResolveModel(t.Context(), actor, "fixture")
	if err != nil || saved.ID != first.ID {
		t.Fatalf("resolve failed: %+v %v", saved, err)
	}
	expectStatus(t, requestAs(router, owner, "POST", "/admin/models/"+second.ID+"/test", ""), 200)
	activate(second.ID, `"`+first.ID+`"`, 200)
	activate(first.ID, `"`+first.ID+`"`, 409)
	activate(first.ID, `"`+second.ID+`"`, 200)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/channels/fixture/state", `{"enabled":false}`), 200)
	retained, err := store.Snapshot(t.Context(), actor.Organization, saved.ID)
	if err != nil || retained.ID != first.ID || retained.Channel.ID != channel.ID {
		t.Fatalf("immutable snapshot failed: %+v %v", retained, err)
	}
}

func TestProviderFailureBoundary(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		select {
		case <-request.Context().Done():
		case <-time.After(300 * time.Millisecond):
		}
	}))
	defer upstream.Close()
	registry, err := llm.New(map[string]string{"fixture": upstream.URL}, map[string]string{"fixture": "secret-fixture-value"})
	if err != nil {
		t.Fatal(err)
	}
	database, _, router, owner, _ := modelFixture(t, registry)
	adminID := createMember(t, database, router, owner, "provider-admin@example.test")
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+adminID+"/role", `{"role":"admin"}`), 200)
	adminCookie, adminCSRF := logIn(t, router, "provider-admin@example.test", accountTestPassword)
	admin := testIdentity{adminCookie, adminCSRF}
	expectStatus(t, requestAs(router, admin, "GET", "/admin/channels", ""), 200)
	expectStatus(t, requestAs(router, admin, "POST", "/admin/channels", `{"key":"forbidden","adapter_id":"mock","adapter_version":"1.0.0","timeout_ms":1000}`), 403)
	expectStatus(t, requestAs(router, owner, "POST", "/admin/channels", `{"key":"fixture","adapter_id":"openai","adapter_version":"1.0.0","timeout_ms":100,"endpoint_ref":"unapproved","credential_ref":"fixture"}`), 400)
	for _, reference := range []string{"missing", "fixture"} {
		channel := createChannelFixture(t, router, owner, `{"key":"fixture","adapter_id":"openai","adapter_version":"1.0.0","timeout_ms":100,"endpoint_ref":"fixture","credential_ref":"`+reference+`"}`)
		model := createModelFixture(t, router, owner, channel.ID)
		expectStatus(t, requestAs(router, admin, "POST", "/admin/models/"+model.ID+"/test", ""), 403)
		result := requestAs(router, owner, "POST", "/admin/models/"+model.ID+"/test", "")
		if reference == "missing" {
			expectStatus(t, result, 503)
		} else {
			expectStatus(t, result, 504)
		}
		if strings.Contains(result.Body.String(), "secret-fixture-value") || strings.Contains(result.Body.String(), upstream.URL) {
			t.Fatal("provider response leaked deployment configuration")
		}
	}
}

func modelFixture(t *testing.T, registry *llm.Registry, generators ...service.MediaGenerator) (*sql.DB, *repository.Identity, http.Handler, testIdentity, domain.Session) {
	t.Helper()
	database, _ := accountFixture(t, &fixtureLimits{remaining: 50})
	store := repository.NewIdentity(database)
	accounts, err := service.NewAccountService(store, &fixtureLimits{remaining: 50})
	if err != nil {
		t.Fatal(err)
	}
	actor, token, err := accounts.Login(t.Context(), "owner@example.test", accountTestPassword, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	models := &service.ModelService{Store: store, Adapters: registry}
	var generator service.MediaGenerator = registry
	if len(generators) > 0 {
		generator = generators[0]
	}
	router := NewPlatformRouter(nil, &Platform{Accounts: accounts, Members: &service.MemberService{Store: store}, Models: models, Media: &service.MediaService{Models: models, Store: store, Generator: generator}, MediaTasks: &service.MediaTaskService{Models: models, Store: store, Adapter: registry}})
	return database, store, router, testIdentity{sessionCookie + "=" + token, service.CSRFToken(token)}, actor
}

func createChannelFixture(t *testing.T, router http.Handler, owner testIdentity, body string) domain.Channel {
	t.Helper()
	response := requestAs(router, owner, "POST", "/admin/channels", body)
	expectStatus(t, response, 201)
	var channel domain.Channel
	if err := json.Unmarshal(response.Body.Bytes(), &channel); err != nil || channel.ID == "" {
		t.Fatal("unexpected channel response")
	}
	return channel
}

func createModelFixture(t *testing.T, router http.Handler, owner testIdentity, channel string) domain.Model {
	t.Helper()
	response := requestAs(router, owner, "POST", "/admin/models", `{"alias":"fixture","channel_revision_id":"`+channel+`","upstream_model":"fixture","max_output_tokens":32}`)
	expectStatus(t, response, 201)
	var model domain.Model
	if err := json.Unmarshal(response.Body.Bytes(), &model); err != nil || model.ID == "" {
		t.Fatal("unexpected model response")
	}
	return model
}
