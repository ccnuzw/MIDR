package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"midr/backend/internal/domain"
	"midr/backend/internal/integrations/llm"
	"midr/backend/internal/repository"
	"midr/backend/internal/service"
)

const taskInput = `{"model_alias":"fixture","prompt":"synthetic picture"}`

type retryingMediaAdapter struct {
	service.AsyncMediaAdapter
	calls int
}

func (adapter *retryingMediaAdapter) PollMediaTask(context.Context, domain.ModelSnapshot, string) (domain.MediaContent, error) {
	adapter.calls++
	if adapter.calls%2 == 0 {
		return domain.MediaContent{}, domain.ErrMediaQueryRetry
	}
	return domain.MediaContent{}, domain.ErrUpstreamRateLimited
}

func asyncMediaFixture(t *testing.T) (*sql.DB, *repository.Identity, http.Handler, testIdentity, domain.Session, *service.MediaTaskService) {
	t.Helper()
	registry, err := llm.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return taskModelFixture(t, registry, `{"key":"fixture","adapter_id":"mock-async-image","adapter_version":"1.0.0","timeout_ms":1000}`, "fixture")
}

func taskModelFixture(t *testing.T, registry *llm.Registry, channelInput, upstreamModel string) (*sql.DB, *repository.Identity, http.Handler, testIdentity, domain.Session, *service.MediaTaskService) {
	t.Helper()
	database, store, router, owner, actor := modelFixture(t, registry)
	channel := createChannelFixture(t, router, owner, channelInput)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/channels/fixture/state", `{"enabled":true}`), 200)
	response := requestAs(router, owner, "POST", "/admin/models", fmt.Sprintf(`{"alias":"fixture","channel_revision_id":%q,"upstream_model":%q,"max_output_tokens":32}`, channel.ID, upstreamModel))
	expectStatus(t, response, 201)
	var model domain.Model
	if err := json.Unmarshal(response.Body.Bytes(), &model); err != nil || model.ID == "" {
		t.Fatalf("invalid task model: %s", response.Body.String())
	}
	expectStatus(t, requestAs(router, owner, "POST", "/admin/models/"+model.ID+"/test", ""), 200)
	expectStatus(t, requestAs(router, owner, "PUT", "/admin/models/fixture/active", `{"revision_id":"`+model.ID+`","expected_revision_id":null}`), 200)
	tasks := &service.MediaTaskService{Models: &service.ModelService{Store: store, Adapters: registry}, Store: store, Adapter: registry}
	return database, store, router, owner, actor, tasks
}

func enqueueTask(t *testing.T, router http.Handler, identity testIdentity, key, input string, status int) domain.MediaTask {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, accountTestOrigin+"/api/v1/media/tasks", strings.NewReader(input))
	request.Header.Set("Origin", accountTestOrigin)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cookie", identity.cookie)
	request.Header.Set("X-CSRF-Token", identity.csrf)
	request.Header.Set("Idempotency-Key", key)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	expectStatus(t, response, status)
	var task domain.MediaTask
	if status == 202 && (json.Unmarshal(response.Body.Bytes(), &task) != nil || task.ID == "") {
		t.Fatalf("invalid task: %s", response.Body)
	}
	return task
}

func readTask(t *testing.T, router http.Handler, identity testIdentity, id string) domain.MediaTask {
	t.Helper()
	response := requestAs(router, identity, "GET", "/media/tasks/"+id, "")
	expectStatus(t, response, 200)
	var task domain.MediaTask
	if err := json.Unmarshal(response.Body.Bytes(), &task); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestMediaTaskLifecycle(t *testing.T) {
	database, store, router, owner, actor, tasks := asyncMediaFixture(t)
	createMember(t, database, router, owner, "async-member@example.test")
	cookie, csrf := logIn(t, router, "async-member@example.test", accountTestPassword)
	member := testIdentity{cookie, csrf}
	initial := enqueueTask(t, router, member, "same", taskInput, 202)
	if got := enqueueTask(t, router, member, "same", taskInput, 202); got.ID != initial.ID {
		t.Fatal("idempotent enqueue created another task")
	}
	enqueueTask(t, router, member, "same", `{"model_alias":"fixture","prompt":"changed"}`, 409)
	other := enqueueTask(t, router, member, "second", taskInput, 202)
	third := enqueueTask(t, router, member, "third", taskInput, 202)
	enqueueTask(t, router, member, "fourth", taskInput, 429)
	for _, method := range []string{"GET", "POST"} {
		path := "/media/tasks/" + initial.ID
		if method == "POST" {
			path += "/cancel"
		}
		expectStatus(t, requestAs(router, owner, method, path, ""), 404)
	}
	for _, id := range []string{other.ID, third.ID, other.ID} {
		expectStatus(t, requestAs(router, member, "POST", "/media/tasks/"+id+"/cancel", ""), 200)
	}
	if err := tasks.ProcessOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	if task := readTask(t, router, member, initial.ID); task.State != "polling" {
		t.Fatalf("submit state = %+v", task)
	}
	if _, err := database.ExecContext(t.Context(), `UPDATE media_tasks SET due_at=now()-interval '1 second' WHERE id=$1`, initial.ID); err != nil {
		t.Fatal(err)
	}
	abandoned, err := store.ClaimMediaTask(t.Context())
	if err != nil || abandoned.ID != initial.ID || abandoned.UpstreamID == "" {
		t.Fatalf("poll lease = %+v, %v", abandoned, err)
	}
	if _, err := database.ExecContext(t.Context(), `UPDATE media_tasks SET lease_until=now()-interval '1 second' WHERE id=$1`, initial.ID); err != nil {
		t.Fatal(err)
	}
	if err := tasks.ProcessOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	completed := readTask(t, router, member, initial.ID)
	if completed.State != "succeeded" || completed.AssetID == "" {
		t.Fatalf("completion = %+v", completed)
	}
	if got := enqueueTask(t, router, member, "same", taskInput, 202); got.ID != initial.ID || got.AssetID != completed.AssetID {
		t.Fatal("terminal idempotent replay lost result")
	}
	if assets, err := store.ListMedia(t.Context(), actor); err != nil || len(assets) != 0 {
		t.Fatalf("owner could list a member's result: %v, %v", assets, err)
	}
	path := "/media/assets/" + completed.AssetID
	expectStatus(t, requestAs(router, member, "GET", path+"/content?download=1", ""), 200)
	expectStatus(t, requestAs(router, owner, "GET", path+"/content", ""), 404)
	expectStatus(t, requestAs(router, member, "POST", "/media/tasks/"+initial.ID+"/cancel", ""), 409)
	expectStatus(t, requestAs(router, member, "DELETE", path, ""), 204)
	if got := readTask(t, router, member, initial.ID); got.State != "succeeded" || got.AssetID != "" {
		t.Fatalf("asset deletion broke terminal record: %+v", got)
	}
}

func TestMediaTaskRecoveryAndPublication(t *testing.T) {
	for _, scenario := range []string{"submit-recovery", "deadline", "revoked", "cancelled", "storage", "disabled"} {
		t.Run(scenario, func(t *testing.T) {
			database, store, router, owner, actor, tasks := asyncMediaFixture(t)
			task := enqueueTask(t, router, owner, "first", taskInput, 202)
			execute := func(query string, args ...any) {
				t.Helper()
				if _, err := database.ExecContext(t.Context(), query, args...); err != nil {
					t.Fatal(err)
				}
			}
			process := func() {
				t.Helper()
				if err := tasks.ProcessOne(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			state, code := "failed", ""
			switch scenario {
			case "submit-recovery":
				state, code = "unknown", "SUBMISSION_UNKNOWN"
				first, err := store.ClaimMediaTask(t.Context())
				if err != nil || first.State != "submitting" {
					t.Fatalf("claim: %v %v", first.State, err)
				}
				if _, err := store.ClaimMediaTask(t.Context()); !errors.Is(err, domain.ErrNotFound) {
					t.Fatalf("duplicate claim: %v", err)
				}
				execute(`UPDATE media_tasks SET lease_until=now()-interval '1 second' WHERE id=$1`, task.ID)
				process()
			case "deadline":
				code = "TASK_TIMEOUT"
				execute(`UPDATE media_tasks SET deadline=now()-interval '1 second' WHERE id=$1`, task.ID)
				process()
			default:
				process()
				if scenario == "storage" {
					execute(`ALTER TABLE media_assets ADD CONSTRAINT fixture_storage_rejection CHECK(false)`)
				}
				execute(`UPDATE media_tasks SET due_at=now()-interval '1 second' WHERE id=$1`, task.ID)
				if scenario == "revoked" || scenario == "cancelled" || scenario == "disabled" {
					work, err := store.ClaimMediaTask(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					switch scenario {
					case "revoked":
						code = "AUTHORIZATION_REVOKED"
						execute(`UPDATE login_sessions SET revoked_at=now() WHERE id=$1`, actor.SessionID)
					case "cancelled":
						state = "cancelled"
						expectStatus(t, requestAs(router, owner, "POST", "/media/tasks/"+task.ID+"/cancel", ""), 200)
					case "disabled":
						code = "MODEL_UNAVAILABLE"
						expectStatus(t, requestAs(router, owner, "PUT", "/admin/channels/fixture/state", `{"enabled":false}`), 200)
					}
					content := domain.MediaContent{MIME: "image/png", Bytes: []byte{1}}
					err = store.PublishMediaTask(t.Context(), work, content)
					if err == nil {
						t.Fatal("invalid lease or authorization published an asset")
					}
					if scenario != "cancelled" {
						execute(`UPDATE media_tasks SET lease_until=now()-interval '1 second' WHERE id=$1`, task.ID)
					}
				} else {
					code = "STORAGE_UNAVAILABLE"
				}
				process()
			}
			stored, err := store.MediaTask(t.Context(), actor, task.ID)
			if err != nil || stored.State != state || stored.ErrorCode != code || stored.AssetID != "" {
				t.Fatalf("result %+v, error %v, want %s/%s", stored, err, state, code)
			}
			var assets int
			if err := database.QueryRowContext(t.Context(), `SELECT count(*) FROM media_assets`).Scan(&assets); err != nil || assets != 0 {
				t.Fatalf("residual assets %d, %v", assets, err)
			}
			var prompt string
			var updated time.Time
			if err := database.QueryRowContext(t.Context(), `SELECT prompt,updated_at FROM media_tasks WHERE id=$1`, task.ID).Scan(&prompt, &updated); err != nil || prompt != "" || updated.IsZero() {
				t.Fatalf("terminal metadata: prompt %q, time %v, error %v", prompt, updated, err)
			}
		})
	}
}

func TestMediaTaskPollBackoff(t *testing.T) {
	database, _, router, owner, _, tasks := asyncMediaFixture(t)
	adapter := &retryingMediaAdapter{AsyncMediaAdapter: tasks.Adapter}
	tasks.Adapter = adapter
	task := enqueueTask(t, router, owner, "backoff", taskInput, 202)
	if err := tasks.ProcessOne(t.Context()); err != nil {
		t.Fatal(err)
	}
	for index, seconds := range []int{1, 2, 4, 8, 16, 30, 30} {
		if _, err := database.ExecContext(t.Context(), `UPDATE media_tasks SET due_at=clock_timestamp() WHERE id=$1`, task.ID); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := tasks.ProcessOne(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		var polls, delay int
		var state, upstream string
		if err := database.QueryRowContext(t.Context(), `SELECT polls, round(extract(epoch FROM due_at-updated_at)), state, upstream_id FROM media_tasks WHERE id=$1`, task.ID).Scan(&polls, &delay, &state, &upstream); err != nil {
			t.Fatal(err)
		}
		if polls != index+1 || adapter.calls != polls || delay != seconds || state != "polling" || upstream != "mock-image-result" {
			t.Fatalf("polls = %d, calls = %d, delay = %ds, state = %s, upstream = %s", polls, adapter.calls, delay, state, upstream)
		}
	}
}

func TestMediaTaskVideoRecovery(t *testing.T) {
	for _, scenario := range []string{"publish", "cancel", "revoke", "storage"} {
		t.Run(scenario, func(t *testing.T) {
			const media = "\x00\x00\x00\x14ftypisom\x00\x00\x02\x00mp41\x00\x00\x00\x09moovx\x00\x00\x00\x09mdatx"
			var submissions atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				switch request.URL.Path {
				case "/compatible-mode/v1/models":
					_, _ = io.WriteString(response, `{"data":[]}`)
				case llm.AlibabaVideoPath:
					submissions.Add(1)
					_, _ = io.WriteString(response, `{"output":{"task_id":"video-1","task_status":"PENDING"}}`)
				case "/api/v1/tasks/video-1":
					_, _ = fmt.Fprintf(response, `{"output":{"task_id":"video-1","task_status":"SUCCEEDED","video_url":"http://%s/clip"}}`, request.Host)
				case "/clip":
					_, _ = io.WriteString(response, media)
				default:
					t.Errorf("unexpected video request %s", request.URL.Path)
					response.WriteHeader(404)
				}
			}))
			defer upstream.Close()
			registry, err := llm.New(map[string]string{"fixture": upstream.URL + llm.AlibabaVideoPath}, map[string]string{"fixture": "fixture-key"})
			if err != nil {
				t.Fatal(err)
			}
			if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": upstream.URL}); err != nil {
				t.Fatal(err)
			}
			database, store, router, owner, actor, worker := taskModelFixture(t, registry,
				`{"key":"fixture","adapter_id":"alibaba-video","adapter_version":"1.0.0","endpoint_ref":"fixture","credential_ref":"fixture","timeout_ms":1000}`, llm.AlibabaVideoModel)
			task := enqueueTask(t, router, owner, "video-recovery", taskInput, 202)
			if err := worker.ProcessOne(t.Context()); err != nil {
				t.Fatal(err)
			}
			execute := func(query string, arguments ...any) {
				t.Helper()
				if _, err := database.ExecContext(t.Context(), query, arguments...); err != nil {
					t.Fatal(err)
				}
			}
			execute(`UPDATE media_tasks SET due_at=clock_timestamp() WHERE id=$1`, task.ID)
			abandoned, err := store.ClaimMediaTask(t.Context())
			if err != nil || abandoned.UpstreamID != "video-1" || abandoned.State != "polling" {
				t.Fatalf("poll lease = %+v, %v", abandoned, err)
			}
			state, code, expectedAssets := "succeeded", "", 1
			switch scenario {
			case "cancel":
				state, expectedAssets = "cancelled", 0
				expectStatus(t, requestAs(router, owner, "POST", "/media/tasks/"+task.ID+"/cancel", ""), 200)
			case "revoke":
				state, code, expectedAssets = "failed", "AUTHORIZATION_REVOKED", 0
				execute(`UPDATE login_sessions SET revoked_at=now() WHERE id=$1`, actor.SessionID)
			case "storage":
				state, code, expectedAssets = "failed", "STORAGE_UNAVAILABLE", 0
				execute(`ALTER TABLE media_assets ADD CONSTRAINT fixture_reject_video CHECK(mime <> 'video/mp4')`)
			}
			if scenario == "cancel" || scenario == "revoke" {
				result := domain.MediaContent{MIME: "video/mp4", Bytes: []byte(media)}
				if err := store.PublishMediaTask(t.Context(), abandoned, result); err == nil {
					t.Fatal("cancelled or revoked lease published video")
				}
			}
			execute(`UPDATE media_tasks SET lease_until=clock_timestamp() WHERE id=$1 AND lease_until IS NOT NULL`, task.ID)
			restarted := service.MediaTaskService{Models: worker.Models, Store: repository.NewIdentity(database), Adapter: registry}
			if err := restarted.ProcessOne(t.Context()); err != nil {
				t.Fatal(err)
			}
			stored, err := store.MediaTask(t.Context(), actor, task.ID)
			if err != nil || stored.State != state || stored.ErrorCode != code || submissions.Load() != 1 {
				t.Fatalf("video task = %+v, %v, submissions = %d", stored, err, submissions.Load())
			}
			var assets int
			if err := database.QueryRowContext(t.Context(), `SELECT count(*) FROM media_assets`).Scan(&assets); err != nil || assets != expectedAssets {
				t.Fatalf("video assets = %d, %v", assets, err)
			}
			if expectedAssets == 1 {
				if stored.AssetMIME != "video/mp4" || stored.AssetID == "" {
					t.Fatalf("video task result = %+v", stored)
				}
				response := requestAs(router, owner, "GET", "/media/assets/"+stored.AssetID+"/content", "")
				expectStatus(t, response, 200)
				if response.Body.String() != media {
					t.Fatal("video bytes changed during publication")
				}
			}
		})
	}
}
