package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"midr/backend/internal/domain"
	"midr/backend/internal/integrations/llm"
)

const mediaInput = `{"model_alias":"fixture","prompt":"synthetic media"}`

type mediaGeneratorFunc func(context.Context, domain.ModelSnapshot, string) (domain.MediaContent, error)

func (generate mediaGeneratorFunc) GenerateMedia(ctx context.Context, model domain.ModelSnapshot, prompt string) (domain.MediaContent, error) {
	return generate(ctx, model, prompt)
}

func enableMockMedia(t *testing.T, router http.Handler, owner testIdentity) {
	t.Helper()
	channel := createChannelFixture(t, router, owner, `{"key":"fixture","adapter_id":"mock-image","adapter_version":"1.0.0","timeout_ms":1000}`)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/channels/fixture/state", `{"enabled":true}`), 200)
	model := createModelFixture(t, router, owner, channel.ID)
	expectStatus(t, requestAs(router, owner, "POST", "/admin/models/"+model.ID+"/test", ""), 200)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/models/fixture/active", `{"revision_id":"`+model.ID+`","expected_revision_id":null}`), 200)
}

func TestMediaAssetsLifecycle(t *testing.T) {
	registry, err := llm.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	database, store, router, owner, _ := modelFixture(t, registry)
	enableMockMedia(t, router, owner)
	createMember(t, database, router, owner, "media-member@example.test")
	memberCookie, memberCSRF := logIn(t, router, "media-member@example.test", accountTestPassword)
	member := testIdentity{memberCookie, memberCSRF}
	text := requestAs(router, member, "GET", "/agent/models", "")
	expectStatus(t, text, 200)
	if strings.Contains(text.Body.String(), "fixture") {
		t.Fatal("media alias leaked into text options")
	}
	available := requestAs(router, member, "GET", "/media/models", "")
	expectStatus(t, available, 200)
	if !strings.Contains(available.Body.String(), `"capability":"image"`) {
		t.Fatal("image model missing from media options")
	}
	generate := func() domain.MediaAsset {
		response := requestAs(router, member, "POST", "/media/assets", mediaInput)
		expectStatus(t, response, 201)
		var asset domain.MediaAsset
		if err := json.Unmarshal(response.Body.Bytes(), &asset); err != nil || asset.ID == "" || asset.MIME != "image/png" || asset.Size == 0 || asset.ExpiresAt.Sub(asset.CreatedAt) < 7*24*time.Hour-time.Second {
			t.Fatalf("invalid media asset: %#v %v", asset, err)
		}
		return asset
	}
	asset := generate()
	path := "/media/assets/" + asset.ID
	expectStatus(t, requestAs(router, owner, "GET", path+"/content", ""), 404)
	expectStatus(t, requestAs(router, owner, "DELETE", path, ""), 404)
	expectStatus(t, requestAs(router, testIdentity{}, "GET", path+"/content", ""), 401)
	ownerAssets := requestAs(router, owner, "GET", "/media/assets", "")
	expectStatus(t, ownerAssets, 200)
	if strings.Contains(ownerAssets.Body.String(), asset.ID) {
		t.Fatal("member's asset appeared in owner list")
	}
	content := requestAs(router, member, "GET", path+"/content?download=1", "")
	expectStatus(t, content, 200)
	if content.Header().Get("Content-Type") != "image/png" || content.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(content.Header().Get("Content-Disposition"), "attachment;") || content.Body.Len() != asset.Size {
		t.Fatalf("unexpected download response: %v", content.Header())
	}
	expectStatus(t, requestAs(router, member, "DELETE", path, ""), 204)
	expectStatus(t, requestAs(router, member, "GET", path+"/content", ""), 404)
	expectStatus(t, requestAs(router, member, "DELETE", path, ""), 404)
	expired := generate()
	if _, err := database.ExecContext(t.Context(), `UPDATE media_assets SET expires_at=now()-interval '1 second' WHERE id=$1`, expired.ID); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, requestAs(router, member, "GET", "/media/assets/"+expired.ID+"/content", ""), 404)
	if purged, err := store.PurgeExpiredMedia(t.Context()); err != nil || purged != 1 {
		t.Fatalf("purged %d with %v", purged, err)
	}
	current := generate()
	if _, err := database.ExecContext(t.Context(), `UPDATE login_sessions SET revoked_at=now() WHERE account_id=(SELECT id FROM accounts WHERE normalized_email='media-member@example.test')`); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, requestAs(router, member, "GET", "/media/assets/"+current.ID+"/content", ""), 401)
}

func TestMediaPublicationFailures(t *testing.T) {
	for _, scenario := range []string{"session-revoked", "member-disabled", "channel-disabled", "storage"} {
		t.Run(scenario, func(t *testing.T) {
			registry, err := llm.New(nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			started := make(chan struct{})
			resume := make(chan struct{})
			generator := mediaGeneratorFunc(func(ctx context.Context, model domain.ModelSnapshot, prompt string) (domain.MediaContent, error) {
				close(started)
				select {
				case <-resume:
					return registry.GenerateMedia(ctx, model, prompt)
				case <-ctx.Done():
					return domain.MediaContent{}, ctx.Err()
				}
			})
			database, store, router, owner, actor := modelFixture(t, registry, generator)
			enableMockMedia(t, router, owner)
			memberID := createMember(t, database, router, owner, "media-generate@example.test")
			cookie, csrf := logIn(t, router, "media-generate@example.test", accountTestPassword)
			member := testIdentity{cookie, csrf}
			finished := make(chan *httptest.ResponseRecorder, 1)
			go func() { finished <- requestAs(router, member, "POST", "/media/assets", mediaInput) }()
			select {
			case <-started:
			case response := <-finished:
				t.Fatalf("generation did not start: %d %s", response.Code, response.Body.String())
			case <-time.After(5 * time.Second):
				close(resume)
				t.Fatal("generation did not start")
			}
			want := 401
			func() {
				defer close(resume)
				switch scenario {
				case "session-revoked":
					session := requestAs(router, member, "GET", "/me/sessions", "")
					expectStatus(t, session, 200)
					if _, err := database.ExecContext(t.Context(), `UPDATE login_sessions SET revoked_at=now() WHERE account_id=$1`, memberID); err != nil {
						t.Fatal(err)
					}
				case "member-disabled":
					expectStatus(t, requestAs(router, owner, "PUT", "/admin/members/"+memberID+"/state", `{"state":"disabled"}`), 200)
				case "channel-disabled":
					want = 409
					expectStatus(t, requestAs(router, owner, "PUT", "/admin/channels/fixture/state", `{"enabled":false}`), 200)
				case "storage":
					want = 503
					if _, err := database.ExecContext(t.Context(), `ALTER TABLE media_assets ADD CONSTRAINT fixture_write_failure CHECK (false)`); err != nil {
						t.Fatal(err)
					}
				}
			}()
			select {
			case result := <-finished:
				expectStatus(t, result, want)
				if strings.Contains(result.Body.String(), "fixture_write_failure") {
					t.Fatal("storage error leaked details")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("publication did not finish")
			}
			var count int
			if err := database.QueryRowContext(t.Context(), `SELECT count(*) FROM media_assets WHERE org_id=$1`, actor.Organization).Scan(&count); err != nil || count != 0 {
				t.Fatalf("unexpected residual assets: %d %v", count, err)
			}
			if items, err := store.ListMedia(t.Context(), actor); err != nil || len(items) != 0 {
				t.Fatalf("unexpected readable assets: %v %v", items, err)
			}
		})
	}
}
