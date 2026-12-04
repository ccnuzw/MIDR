package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"midr/backend/internal/domain"
)

const Mock = "mock"
const Compatible = "openai"
const Anthropic = "anthropic"
const Responses = "openai-responses"
const Version = "1.0.0"

type Registry struct {
	endpoints    map[string]string
	credentials  map[string]string
	mediaOrigins map[string]string
	vertexOutput map[string]string
	client       *http.Client
}

func New(endpoints, credentials map[string]string) (*Registry, error) {
	for _, raw := range endpoints {
		endpoint, err := url.Parse(raw)
		if err != nil || !approvedURL(endpoint) {
			return nil, domain.ErrInvalidInput
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Registry{endpoints: endpoints, credentials: credentials, client: &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func approvedURL(endpoint *url.URL) bool {
	if endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" {
		return false
	}
	if endpoint.Scheme == "https" {
		return true
	}
	address, err := netip.ParseAddr(endpoint.Hostname())
	return endpoint.Scheme == "http" && err == nil && address.IsLoopback()
}

func (registry *Registry) Catalog() []domain.AdapterInfo {
	items := []domain.AdapterInfo{
		{ID: Mock, Version: Version, Capabilities: []string{"text"}},
		{ID: Compatible, Version: Version, Capabilities: []string{"text"}},
		{ID: Anthropic, Version: Version, Capabilities: []string{"text"}},
		{ID: Responses, Version: Version, Capabilities: []string{"text"}},
		{ID: MockImage, Version: Version, Capabilities: []string{"image"}},
		{ID: OpenAIImage, Version: Version, Capabilities: []string{"image"}},
		{ID: AgnesImage, Version: Version, Capabilities: []string{"image"}},
		{ID: DoubaoImage, Version: Version, Capabilities: []string{"image"}},
		{ID: ChatImage, Version: Version, Capabilities: []string{"image"}},
		{ID: DoubaoAudio, Version: Version, Capabilities: []string{"audio"}},
		{ID: MockAsyncImage, Version: Version, Capabilities: []string{"async-image"}},
		{ID: AlibabaImage, Version: Version, Capabilities: []string{"async-image"}},
		{ID: AlibabaVideo, Version: Version, Capabilities: []string{"async-video"}},
	}
	for _, protocol := range queuedProtocols {
		items = append(items, domain.AdapterInfo{ID: protocol.id, Version: Version, Capabilities: []string{protocol.capability}, ProbeScope: protocol.probeScope()})
	}
	return items
}

func (registry *Registry) Approved(channel domain.Channel) bool {
	if channel.AdapterVersion != Version {
		return false
	}
	switch channel.AdapterID {
	case Mock, MockImage, MockAsyncImage:
		return channel.EndpointRef == "" && channel.CredentialRef == ""
	case AlibabaImage, AlibabaVideo:
		_, approved := registry.alibabaEndpoint(channel)
		return approved
	case Compatible, Anthropic, Responses, OpenAIImage, AgnesImage, DoubaoImage, ChatImage, DoubaoAudio:
		return registry.endpoints[channel.EndpointRef] != "" && channel.CredentialRef != ""
	default:
		protocol := queuedMediaProtocol(channel.AdapterID)
		raw := registry.endpoints[channel.EndpointRef]
		endpoint, err := url.Parse(raw)
		return protocol.id != "" && raw != "" && err == nil && protocol.allowsPath(endpoint.EscapedPath()) && channel.CredentialRef != ""
	}
}

func (registry *Registry) Configured(channel domain.Channel) bool {
	return registry.Approved(channel) && (domain.Fits(channel.AdapterID, Mock, MockImage, MockAsyncImage) || registry.credentials[channel.CredentialRef] != "") &&
		(!(domain.Fits(channel.AdapterID, AlibabaImage, AlibabaVideo) || queuedMediaProtocol(channel.AdapterID).needsOrigin) || registry.mediaOrigins[channel.EndpointRef] != "")
}

func (registry *Registry) Probe(ctx context.Context, snapshot domain.ModelSnapshot) error {
	if queuedMediaProtocol(snapshot.Channel.AdapterID).id != "" {
		session, err := registry.queuedSession(snapshot)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, mediaStepTimeout(snapshot.Channel))
		defer cancel()
		return session.probe(ctx)
	}
	if domain.Fits(snapshot.Channel.AdapterID, AlibabaImage, AlibabaVideo, MockAsyncImage) {
		return registry.probeAsyncMedia(ctx, snapshot)
	}
	if MediaCapability(snapshot.Channel.AdapterID) != "" {
		_, err := registry.GenerateMedia(ctx, snapshot, "A small blue circle.")
		return err
	}
	limit := 16
	if snapshot.Channel.AdapterID == Responses {
		limit = 512
	}
	_, err := registry.Complete(ctx, snapshot, []domain.TextMessage{{Role: "user", Content: "Reply with OK."}}, min(limit, snapshot.MaxOutputTokens))
	return err
}

func (registry *Registry) Complete(ctx context.Context, snapshot domain.ModelSnapshot, messages []domain.TextMessage, maxTokens int) (domain.TextResult, error) {
	if MediaCapability(snapshot.Channel.AdapterID) != "" || domain.Fits(snapshot.Channel.AdapterID, AlibabaImage, AlibabaVideo, MockAsyncImage) || queuedMediaProtocol(snapshot.Channel.AdapterID).id != "" {
		return domain.TextResult{}, domain.ErrConflict
	}
	if !registry.Configured(snapshot.Channel) {
		return domain.TextResult{}, domain.ErrUnavailable
	}
	if len(messages) == 0 || maxTokens < 1 || maxTokens > snapshot.MaxOutputTokens {
		return domain.TextResult{}, domain.ErrInvalidInput
	}
	for _, message := range messages {
		if !domain.Fits(message.Role, "system", "user", "assistant") || strings.TrimSpace(message.Content) == "" {
			return domain.TextResult{}, domain.ErrInvalidInput
		}
	}
	if snapshot.Channel.AdapterID == Mock {
		if err := ctx.Err(); err != nil {
			return domain.TextResult{}, err
		}
		return domain.TextResult{Text: "小灵已完成文本处理：" + messages[len(messages)-1].Content, FinishReason: "stop"}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(snapshot.Channel.TimeoutMS)*time.Millisecond)
	defer cancel()
	body, err := protocolInput(snapshot.Channel.AdapterID, snapshot.UpstreamModel, messages, maxTokens)
	if err != nil {
		return domain.TextResult{}, err
	}
	data, err := json.Marshal(body)
	if err != nil {
		return domain.TextResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, registry.endpoints[snapshot.Channel.EndpointRef], bytes.NewReader(data))
	if err != nil {
		return domain.TextResult{}, domain.ErrUnavailable
	}
	credential := registry.credentials[snapshot.Channel.CredentialRef]
	if snapshot.Channel.AdapterID == Anthropic {
		request.Header.Set("x-api-key", credential)
		request.Header.Set("anthropic-version", "2023-06-01")
	} else {
		request.Header.Set("Authorization", "Bearer "+credential)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := registry.client.Do(request)
	if err != nil {
		return domain.TextResult{}, upstreamError(ctx, domain.ErrUpstreamRejected)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return domain.TextResult{}, domain.ErrUpstreamRateLimited
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return domain.TextResult{}, domain.ErrUpstreamRejected
	}
	const responseLimit = 2 << 20
	encoded, err := io.ReadAll(io.LimitReader(response.Body, responseLimit+1))
	if err != nil {
		return domain.TextResult{}, upstreamError(ctx, domain.ErrUpstreamInvalidResponse)
	}
	if len(encoded) > responseLimit {
		return domain.TextResult{}, domain.ErrUpstreamInvalidResponse
	}
	return protocolResult(snapshot.Channel.AdapterID, encoded)
}

func upstreamError(ctx context.Context, fallback error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return domain.ErrUpstreamTimeout
	}
	return fallback
}
