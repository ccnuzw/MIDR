package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"midr/backend/internal/domain"
)

const (
	MockImage   = "mock-image"
	OpenAIImage = "openai-image"
	AgnesImage  = "agnes-image"
	DoubaoImage = "doubao-image"
	ChatImage   = "openai-chat-image"
	DoubaoAudio = "doubao-audio"
)

func MediaCapability(adapter string) string {
	switch adapter {
	case MockImage, OpenAIImage, AgnesImage, DoubaoImage, ChatImage:
		return "image"
	case DoubaoAudio:
		return "audio"
	default:
		return ""
	}
}

func (registry *Registry) ConfigureMediaOrigins(origins map[string]string) error {
	approved := make(map[string]string, len(origins))
	for ref, raw := range origins {
		parsed, err := url.Parse(raw)
		if err != nil || !approvedURL(parsed) || (parsed.Path != "" && parsed.EscapedPath() != "/") || registry.endpoints[ref] == "" {
			return domain.ErrInvalidInput
		}
		approved[ref] = originOf(parsed)
	}
	registry.mediaOrigins = approved
	return nil
}

func originOf(address *url.URL) string {
	return address.Scheme + "://" + strings.ToLower(address.Host)
}

func mediaRequest(adapter, model, prompt string) map[string]any {
	input := map[string]any{"model": model, "prompt": prompt}
	switch adapter {
	case OpenAIImage:
		input["n"] = 1
		if model == "dall-e-2" || model == "dall-e-3" {
			input["response_format"] = "url"
		}
	case AgnesImage:
		input["extra_body"] = map[string]string{"response_format": "url"}
	case DoubaoImage:
		input["response_format"] = "url"
		input["watermark"] = false
	case ChatImage:
		delete(input, "prompt")
		input["messages"] = []domain.TextMessage{{Role: "user", Content: prompt}}
		input["stream"] = false
	case DoubaoAudio:
		delete(input, "prompt")
		input["text_prompt"] = prompt
		input["audio_config"] = map[string]string{"format": "mp3"}
	}
	return input
}

func (registry *Registry) GenerateMedia(ctx context.Context, snapshot domain.ModelSnapshot, prompt string) (domain.MediaContent, error) {
	channel := snapshot.Channel
	capability := MediaCapability(channel.AdapterID)
	if capability == "" {
		return domain.MediaContent{}, domain.ErrConflict
	}
	if !registry.Configured(channel) {
		return domain.MediaContent{}, domain.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(channel.TimeoutMS)*time.Millisecond)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return domain.MediaContent{}, upstreamError(ctx, err)
	}
	if channel.AdapterID == MockImage {
		var buffer bytes.Buffer
		frame := image.NewRGBA(image.Rect(0, 0, 320, 200))
		for vertical := range 200 {
			for horizontal := range 320 {
				frame.SetRGBA(horizontal, vertical, color.RGBA{R: uint8(35 + horizontal/4), G: uint8(48 + vertical/2), B: 205, A: 255})
			}
		}
		if err := png.Encode(&buffer, frame); err != nil {
			return domain.MediaContent{}, err
		}
		if ctx.Err() != nil {
			return domain.MediaContent{}, upstreamError(ctx, domain.ErrUpstreamInvalidResponse)
		}
		return validateMedia(capability, buffer.Bytes())
	}
	body, err := json.Marshal(mediaRequest(channel.AdapterID, snapshot.UpstreamModel, prompt))
	if err != nil {
		return domain.MediaContent{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, registry.endpoints[channel.EndpointRef], bytes.NewReader(body))
	if err != nil {
		return domain.MediaContent{}, domain.ErrUnavailable
	}
	credential := registry.credentials[channel.CredentialRef]
	if channel.AdapterID == DoubaoAudio {
		request.Header.Set("X-Api-Key", credential)
	} else {
		request.Header.Set("Authorization", "Bearer "+credential)
	}
	request.Header.Set("Content-Type", "application/json")
	encoded, err := registry.readMediaResponse(request, base64.StdEncoding.EncodedLen(domain.MaxMediaBytes)+65536)
	if err != nil {
		return domain.MediaContent{}, err
	}
	inline, address, err := mediaResult(channel.AdapterID, encoded)
	if err != nil {
		return domain.MediaContent{}, err
	}
	var content []byte
	if inline != "" {
		if len(inline) > base64.StdEncoding.EncodedLen(domain.MaxMediaBytes) {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		content, err = base64.StdEncoding.Strict().DecodeString(inline)
		if err != nil {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
	} else {
		content, err = registry.downloadMedia(ctx, channel.EndpointRef, address)
		if err != nil {
			return domain.MediaContent{}, err
		}
	}
	result, err := validateMedia(capability, content)
	if ctx.Err() != nil {
		return domain.MediaContent{}, upstreamError(ctx, domain.ErrUpstreamInvalidResponse)
	}
	return result, err
}

func (registry *Registry) readMediaResponse(request *http.Request, limit int) ([]byte, error) {
	content, err := registry.readBoundedMediaResponse(request, limit)
	if err == domain.ErrMediaTooLarge {
		return nil, domain.ErrUpstreamInvalidResponse
	}
	return content, err
}

func (registry *Registry) readBoundedMediaResponse(request *http.Request, limit int) ([]byte, error) {
	response, err := registry.client.Do(request)
	if err != nil {
		return nil, upstreamError(request.Context(), domain.ErrUpstreamRejected)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return nil, domain.ErrUpstreamRateLimited
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, domain.ErrUpstreamRejected
	}
	if response.ContentLength > int64(limit) {
		return nil, domain.ErrMediaTooLarge
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, int64(limit)+1))
	if err != nil {
		return nil, upstreamError(request.Context(), domain.ErrUpstreamInvalidResponse)
	}
	if len(content) > limit {
		return nil, domain.ErrMediaTooLarge
	}
	return content, nil
}

func (registry *Registry) downloadMedia(ctx context.Context, ref, raw string) ([]byte, error) {
	content, err := registry.downloadBoundedMedia(ctx, ref, raw)
	if err == domain.ErrMediaTooLarge {
		return nil, domain.ErrUpstreamInvalidResponse
	}
	return content, err
}

func (registry *Registry) downloadBoundedMedia(ctx context.Context, ref, raw string) ([]byte, error) {
	address, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 8192 || address.User != nil || address.Fragment != "" || address.Opaque != "" || registry.mediaOrigins[ref] != originOf(address) {
		return nil, domain.ErrUpstreamInvalidResponse
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, domain.ErrUpstreamInvalidResponse
	}
	return registry.readBoundedMediaResponse(request, domain.MaxMediaBytes)
}

func mediaResult(adapter string, raw []byte) (string, string, error) {
	var response struct {
		Code *int   `json:"code"`
		URL  string `json:"url"`
		Data []struct {
			Base64 string `json:"b64_json"`
			URL    string `json:"url"`
		} `json:"data"`
		Choices []struct {
			Message struct {
				Images  []json.RawMessage `json:"images"`
				Content json.RawMessage   `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return "", "", domain.ErrUpstreamInvalidResponse
	}
	switch adapter {
	case DoubaoAudio:
		if response.Code != nil && *response.Code != 0 && *response.Code != 20000000 {
			return "", "", domain.ErrUpstreamRejected
		}
		if response.URL != "" {
			return "", response.URL, nil
		}
	case ChatImage:
		if len(response.Choices) != 0 {
			message := response.Choices[0].Message
			if address := chatMediaURL(message.Images, message.Content); address != "" {
				return "", address, nil
			}
		}
	default:
		for _, item := range response.Data {
			if item.Base64 != "" || item.URL != "" {
				return item.Base64, item.URL, nil
			}
		}
	}
	return "", "", domain.ErrUpstreamInvalidResponse
}

var markdownImageLink = regexp.MustCompile(`!\[[^\]]*\]\(\s*<?(https?://[^\s)>]+)>?(?:\s+"[^"]*")?\s*\)`)
var bareImageLink = regexp.MustCompile(`https?://[^\s"'<>()\[\]]+`)

func chatMediaURL(images []json.RawMessage, content json.RawMessage) string {
	for _, entry := range images {
		if address := imageEntry(entry); isHTTPLink(address) {
			return address
		}
	}
	var parts []json.RawMessage
	if json.Unmarshal(content, &parts) == nil {
		for _, entry := range parts {
			var text string
			if json.Unmarshal(entry, &text) == nil {
				if address := imageLinkFromText(text); address != "" {
					return address
				}
				continue
			}
			var part struct {
				Type  string          `json:"type"`
				Image json.RawMessage `json:"image_url"`
				Text  string          `json:"text"`
			}
			if json.Unmarshal(entry, &part) != nil {
				continue
			}
			if part.Type == "image_url" || (len(part.Image) != 0 && part.Text == "") {
				if address := imageEntry(entry); isHTTPLink(address) {
					return address
				}
			}
			if address := imageLinkFromText(part.Text); address != "" {
				return address
			}
		}
	}
	var text string
	_ = json.Unmarshal(content, &text)
	return imageLinkFromText(text)
}

func isHTTPLink(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Host != "" && domain.Fits(parsed.Scheme, "http", "https")
}

func imageLinkFromText(text string) string {
	if match := markdownImageLink.FindStringSubmatch(text); len(match) == 2 {
		return match[1]
	}
	for _, candidate := range bareImageLink.FindAllString(text, -1) {
		parsed, err := url.Parse(candidate)
		if err == nil && domain.Fits(strings.ToLower(path.Ext(parsed.Path)), ".png", ".jpeg", ".jpg") {
			return candidate
		}
	}
	return ""
}

func imageEntry(entry json.RawMessage) string {
	var direct string
	if json.Unmarshal(entry, &direct) == nil {
		return direct
	}
	var item struct {
		Image json.RawMessage `json:"image_url"`
		URL   string          `json:"url"`
	}
	if json.Unmarshal(entry, &item) != nil {
		return ""
	}
	if json.Unmarshal(item.Image, &direct) == nil && direct != "" {
		return direct
	}
	var nested struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(item.Image, &nested) == nil && nested.URL != "" {
		return nested.URL
	}
	return item.URL
}
