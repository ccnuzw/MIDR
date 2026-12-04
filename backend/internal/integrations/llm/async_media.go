package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"midr/backend/internal/domain"
)

const MockAsyncImage = "mock-async-image"
const AlibabaImage = "alibaba-image"
const AlibabaImagePath = "/api/v1/services/aigc/text2image/image-synthesis"
const AlibabaVideo = "alibaba-video"
const AlibabaVideoPath = "/api/v1/services/aigc/video-generation/video-synthesis"
const AlibabaVideoModel = "wan2.7-t2v"

func mediaStepTimeout(channel domain.Channel) time.Duration {
	return min(30*time.Second, time.Duration(channel.TimeoutMS)*time.Millisecond)
}

var providerTaskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,160}$`)

type dashScopeTask struct {
	Code   string `json:"code"`
	Output struct {
		ID       string `json:"task_id"`
		Status   string `json:"task_status"`
		VideoURL string `json:"video_url"`
		Results  []struct {
			URL string `json:"url"`
		} `json:"results"`
	} `json:"output"`
}

func (registry *Registry) alibabaEndpoint(channel domain.Channel) (*url.URL, bool) {
	var path string
	switch channel.AdapterID {
	case AlibabaImage:
		path = AlibabaImagePath
	case AlibabaVideo:
		path = AlibabaVideoPath
	default:
		return nil, false
	}
	endpoint, err := url.Parse(registry.endpoints[channel.EndpointRef])
	return endpoint, err == nil && endpoint.EscapedPath() == path && channel.CredentialRef != ""
}

func (registry *Registry) probeAsyncMedia(ctx context.Context, snapshot domain.ModelSnapshot) error {
	if !registry.Configured(snapshot.Channel) {
		return domain.ErrUnavailable
	}
	if snapshot.Channel.AdapterID == MockAsyncImage {
		return nil
	}
	if snapshot.Channel.AdapterID == AlibabaVideo && snapshot.UpstreamModel != AlibabaVideoModel {
		return domain.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, mediaStepTimeout(snapshot.Channel))
	defer cancel()
	endpoint, _ := registry.alibabaEndpoint(snapshot.Channel)
	endpoint.Path = "/compatible-mode/v1/models"
	endpoint.RawPath = ""
	request, err := registry.alibabaRequest(ctx, snapshot.Channel, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return err
	}
	_, err = registry.readMediaResponse(request, 2<<20)
	return err
}

func (registry *Registry) SubmitMediaTask(ctx context.Context, snapshot domain.ModelSnapshot, prompt string) (string, error) {
	if queuedMediaProtocol(snapshot.Channel.AdapterID).id != "" {
		session, err := registry.queuedSession(snapshot)
		if err != nil {
			return "", err
		}
		return session.submit(ctx, prompt)
	}
	if !registry.Configured(snapshot.Channel) {
		return "", domain.ErrUnavailable
	}
	if snapshot.Channel.AdapterID == MockAsyncImage {
		return "mock-image-result", nil
	}
	endpoint, approved := registry.alibabaEndpoint(snapshot.Channel)
	if !approved || (snapshot.Channel.AdapterID == AlibabaVideo && snapshot.UpstreamModel != AlibabaVideoModel) {
		return "", domain.ErrUnavailable
	}
	parameters := map[string]any{"n": 1}
	if snapshot.Channel.AdapterID == AlibabaVideo {
		parameters = map[string]any{"resolution": "720P", "ratio": "16:9", "duration": 5}
	}
	body, err := json.Marshal(map[string]any{
		"model":      snapshot.UpstreamModel,
		"input":      map[string]string{"prompt": prompt},
		"parameters": parameters,
	})
	if err != nil {
		return "", err
	}
	request, err := registry.alibabaRequest(ctx, snapshot.Channel, http.MethodPost, endpoint.String(), body)
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-DashScope-Async", "enable")
	parsed, err := registry.readAsyncMedia(request, true)
	if err != nil {
		return "", err
	}
	if !providerTaskID.MatchString(parsed.Output.ID) {
		return "", domain.ErrMediaSubmissionUnknown
	}
	return parsed.Output.ID, nil
}

func (registry *Registry) PollMediaTask(ctx context.Context, snapshot domain.ModelSnapshot, upstreamID string) (domain.MediaContent, error) {
	if queuedMediaProtocol(snapshot.Channel.AdapterID).id != "" {
		session, err := registry.queuedSession(snapshot)
		if err != nil {
			return domain.MediaContent{}, err
		}
		return session.poll(ctx, upstreamID)
	}
	if !registry.Configured(snapshot.Channel) {
		return domain.MediaContent{}, domain.ErrUnavailable
	}
	if snapshot.Channel.AdapterID == MockAsyncImage {
		snapshot.Channel.AdapterID = MockImage
		return registry.GenerateMedia(ctx, snapshot, "mock image")
	}
	endpoint, approved := registry.alibabaEndpoint(snapshot.Channel)
	if !approved || !providerTaskID.MatchString(upstreamID) {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	endpoint.Path, endpoint.RawPath = "/api/v1/tasks/"+upstreamID, ""
	request, err := registry.alibabaRequest(ctx, snapshot.Channel, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return domain.MediaContent{}, err
	}
	parsed, err := registry.readAsyncMedia(request, false)
	if err != nil {
		return domain.MediaContent{}, err
	}
	if parsed.Output.ID != "" && parsed.Output.ID != upstreamID {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	switch parsed.Output.Status {
	case "PENDING", "RUNNING":
		return domain.MediaContent{}, nil
	case "FAILED", "CANCELED", "UNKNOWN":
		return domain.MediaContent{}, domain.ErrUpstreamRejected
	case "SUCCEEDED":
		if snapshot.Channel.AdapterID == AlibabaVideo {
			content, err := registry.downloadBoundedMedia(ctx, snapshot.Channel.EndpointRef, parsed.Output.VideoURL)
			if err != nil {
				return domain.MediaContent{}, err
			}
			return validateMP4(content)
		}
		for _, result := range parsed.Output.Results {
			if result.URL != "" {
				content, err := registry.downloadMedia(ctx, snapshot.Channel.EndpointRef, result.URL)
				if err != nil {
					return domain.MediaContent{}, err
				}
				return validateMedia("image", content)
			}
		}
	default:
		return domain.MediaContent{}, domain.ErrMediaQueryRetry
	}
	return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
}

func (registry *Registry) alibabaRequest(ctx context.Context, channel domain.Channel, method, endpoint string, body []byte) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	request.Header.Set("Authorization", "Bearer "+registry.credentials[channel.CredentialRef])
	return request, nil
}

func (registry *Registry) readAsyncMedia(request *http.Request, submitting bool) (dashScopeTask, error) {
	var result dashScopeTask
	uncertain := domain.ErrMediaQueryRetry
	if submitting {
		uncertain = domain.ErrMediaSubmissionUnknown
	}
	response, err := registry.client.Do(request)
	if err != nil {
		return result, uncertain
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusTooManyRequests:
		return result, domain.ErrUpstreamRateLimited
	case response.StatusCode >= 500 || response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusConflict:
		return result, uncertain
	case response.StatusCode < 200 || response.StatusCode >= 300:
		return result, domain.ErrUpstreamRejected
	}
	const limit = 128 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, &result) != nil {
		return result, uncertain
	}
	if result.Code != "" && result.Output.ID == "" && result.Output.Status == "" {
		return result, domain.ErrUpstreamRejected
	}
	return result, nil
}
