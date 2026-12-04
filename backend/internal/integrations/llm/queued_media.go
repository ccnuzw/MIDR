package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"midr/backend/internal/domain"
)

type queuedProtocol struct {
	id, path, capability string
	needsOrigin          bool
}

var queuedProtocols = []queuedProtocol{
	{"agnes-video", "/v1/videos", "async-video", true},
	{"doubao-video", "/api/v3/contents/generations/tasks", "async-video", true},
	{"google", "/v1beta/models", "async-video", false},
	{"hailuo", "/v1/video_generation", "async-video", true},
	{"jimeng", "/", "async-video", true},
	{"kling", "/v1/videos/text2video", "async-video", true},
	{"new-api-video", "/v1/videos", "async-video", false},
	{"sora", "/v1/videos", "async-video", false},
	{"vertex-ai", "", "async-video", false},
	{"vidu", "/ent/v2/text2video", "async-video", true},
	{"xai", "/v1/videos/generations", "async-video", true},
	{"incho", "/api/v1/song/generate", "async-audio", true},
	{"sunoapi-music", "/suno/submit/MUSIC", "async-audio", true},
	{"sunoapi-lyrics", "/suno/submit/LYRICS", "async-lyrics", false},
}

var vertexEndpointPath = regexp.MustCompile(`^/v1/projects/[a-z0-9-]+/locations/[a-z0-9-]+/publishers/google/models$`)

func queuedMediaProtocol(id string) queuedProtocol {
	for _, protocol := range queuedProtocols {
		if protocol.id == id {
			return protocol
		}
	}
	return queuedProtocol{}
}

func (protocol queuedProtocol) allowsPath(path string) bool {
	switch protocol.id {
	case "vertex-ai":
		return vertexEndpointPath.MatchString(path)
	case "google":
		return path == protocol.path || path == "/v1/models"
	case "hailuo":
		return path == protocol.path || path == "/v2/video_generation"
	case "jimeng":
		return path == "" || path == "/"
	default:
		return path == protocol.path
	}
}

type queuedCall struct {
	method, path string
	query        url.Values
	body         map[string]any
}

type queuedSession struct {
	registry   *Registry
	snapshot   domain.ModelSnapshot
	protocol   queuedProtocol
	endpoint   *url.URL
	credential string
}

func (registry *Registry) queuedSession(snapshot domain.ModelSnapshot) (queuedSession, error) {
	channel := snapshot.Channel
	endpoint, err := url.Parse(registry.endpoints[channel.EndpointRef])
	protocol := queuedMediaProtocol(channel.AdapterID)
	if err != nil || protocol.id == "" || !registry.Configured(channel) {
		return queuedSession{}, domain.ErrUnavailable
	}
	if !queuedModelID.MatchString(snapshot.UpstreamModel) ||
		(protocol.id == "vidu" && snapshot.UpstreamModel == "vidu2.0") ||
		(protocol.id == "hailuo" && (snapshot.UpstreamModel == "S2V-01" ||
			(snapshot.UpstreamModel == "MiniMax-H3") != (endpoint.Path == "/v2/video_generation"))) {
		return queuedSession{}, domain.ErrInvalidInput
	}
	return queuedSession{registry, snapshot, protocol, endpoint, registry.credentials[channel.CredentialRef]}, nil
}

func (session queuedSession) request(ctx context.Context, call queuedCall) (*http.Request, error) {
	address := *session.endpoint
	address.Path, address.RawPath, address.RawQuery = call.path, "", call.query.Encode()
	var body []byte
	if call.body != nil {
		var err error
		body, err = json.Marshal(call.body)
		if err != nil {
			return nil, domain.ErrInvalidInput
		}
	}
	request, err := http.NewRequestWithContext(ctx, call.method, address.String(), bytes.NewReader(body))
	if err != nil {
		return nil, domain.ErrInvalidInput
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	switch session.protocol.id {
	case "google":
		request.Header.Set("X-Goog-Api-Key", session.credential)
	case "vertex-ai":
		request.Header.Set("Authorization", "Bearer "+session.credential)
	case "jimeng":
		err = signJimeng(request, body, session.credential, time.Now())
	case "kling":
		var token string
		token, err = klingJWT(session.credential, time.Now())
		request.Header.Set("Authorization", "Bearer "+token)
	case "vidu":
		request.Header.Set("Authorization", "Token "+session.credential)
	default:
		request.Header.Set("Authorization", "Bearer "+session.credential)
		if session.protocol.id == "incho" {
			request.Header.Set("X-Incho-Source", "plugins")
		}
	}
	if err != nil {
		return nil, err
	}
	return request, nil
}

type providerObject map[string]json.RawMessage

func (object providerObject) text(key string) string {
	var value string
	_ = json.Unmarshal(object[key], &value)
	return value
}

func (object providerObject) identifier(key string) string {
	if value := object.text(key); value != "" {
		return value
	}
	var value uint64
	if json.Unmarshal(object[key], &value) == nil && value > 0 {
		return string(object[key])
	}
	return ""
}

func (object providerObject) object(key string) providerObject {
	var value providerObject
	_ = json.Unmarshal(object[key], &value)
	return value
}

func (object providerObject) list(key string) []providerObject {
	var value []providerObject
	if json.Unmarshal(object[key], &value) != nil {
		return nil
	}
	return value
}

func firstProviderObject(items []providerObject) providerObject {
	if len(items) > 0 {
		return items[0]
	}
	return nil
}

func (object providerObject) has(key string) bool {
	value := object[key]
	return len(value) != 0 && string(value) != "null"
}

func (session queuedSession) execute(ctx context.Context, call queuedCall, submitting bool) (providerObject, error) {
	request, err := session.request(ctx, call)
	if err != nil {
		return nil, err
	}
	limit := 256 << 10
	if session.protocol.id == "vertex-ai" && !submitting {
		limit += base64.StdEncoding.EncodedLen(domain.MaxMediaBytes)
	}
	return session.registry.readQueuedResponse(request, limit, submitting)
}

func (registry *Registry) readQueuedResponse(request *http.Request, limit int, submitting bool) (providerObject, error) {
	uncertain := domain.ErrMediaQueryRetry
	if submitting {
		uncertain = domain.ErrMediaSubmissionUnknown
	}
	response, err := registry.client.Do(request)
	if err != nil {
		return nil, uncertain
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusTooManyRequests:
		return nil, domain.ErrUpstreamRateLimited
	case response.StatusCode >= 500 || response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusConflict:
		return nil, uncertain
	case response.StatusCode < 200 || response.StatusCode >= 300:
		return nil, domain.ErrUpstreamRejected
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, int64(limit)+1))
	if len(data) > limit && !submitting {
		return nil, domain.ErrMediaTooLarge
	}
	var result providerObject
	if err != nil || len(data) > limit || json.Unmarshal(data, &result) != nil || result == nil {
		return nil, uncertain
	}
	return result, nil
}

func (session queuedSession) submit(ctx context.Context, prompt string) (string, error) {
	call, err := session.submitCall(prompt)
	if err != nil {
		return "", err
	}
	session, err = session.authenticate(ctx)
	if err != nil {
		return "", err
	}
	result, err := session.execute(ctx, call, true)
	if err != nil {
		return "", err
	}
	if err = session.checkResponse(result); err != nil {
		return "", err
	}
	id := session.resultID(result)
	if !session.validTaskID(id) {
		return "", domain.ErrMediaSubmissionUnknown
	}
	return id, nil
}

func (session queuedSession) poll(ctx context.Context, id string) (domain.MediaContent, error) {
	if !session.validTaskID(id) {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	session, err := session.authenticate(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrUpstreamTimeout) || errors.Is(err, domain.ErrMediaQueryRetry) {
			return domain.MediaContent{}, domain.ErrMediaQueryRetry
		}
		return domain.MediaContent{}, err
	}
	result, err := session.execute(ctx, session.pollCall(id), false)
	if err != nil {
		return domain.MediaContent{}, err
	}
	if err = session.checkResponse(result); err != nil {
		return domain.MediaContent{}, err
	}
	return session.pollResult(ctx, id, result)
}

func (session queuedSession) publicAsset(ctx context.Context, address string) (domain.MediaContent, error) {
	content, err := session.registry.downloadBoundedMedia(ctx, session.snapshot.Channel.EndpointRef, address)
	if err != nil {
		return domain.MediaContent{}, err
	}
	if session.protocol.capability == "async-audio" {
		return validateMedia("audio", content)
	}
	return validateMP4(content)
}

func (session queuedSession) privateVideo(ctx context.Context, address string) (domain.MediaContent, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || originOf(request.URL) != originOf(session.endpoint) {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	if session.protocol.id == "google" {
		request.Header.Set("X-Goog-Api-Key", session.credential)
	} else {
		request.Header.Set("Authorization", "Bearer "+session.credential)
	}
	data, err := session.registry.readBoundedMediaResponse(request, domain.MaxMediaBytes)
	if err != nil {
		return domain.MediaContent{}, err
	}
	return validateMP4(data)
}

func lyricsAsset(text string) (domain.MediaContent, error) {
	if len(text) > 128<<10 {
		return domain.MediaContent{}, domain.ErrMediaTooLarge
	}
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	return domain.MediaContent{MIME: "text/plain", Bytes: []byte(text)}, nil
}
