package llm

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"midr/backend/internal/domain"
)

const vertexTokenURL = "https://oauth2.googleapis.com/token"

var queuedModelID = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,159}$`)
var googleFilePath = regexp.MustCompile(`^/(v1beta|v1)/files/[A-Za-z0-9_-]+:download$`)
var cloudAccessKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,160}$`)
var gcsBucket = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$`)

func gcsLocation(raw string) (bucket, object string, valid bool) {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "gs" || !gcsBucket.MatchString(address.Host) || address.User != nil ||
		address.RawQuery != "" || address.ForceQuery || address.Fragment != "" || strings.Contains(raw, "#") {
		return "", "", false
	}
	object = strings.TrimPrefix(address.Path, "/")
	if len(object) > 1024 || strings.ContainsAny(object, "\x00\r\n\\") {
		return "", "", false
	}
	if object != "" {
		for _, segment := range strings.Split(strings.TrimSuffix(object, "/"), "/") {
			if segment == "" || segment == "." || segment == ".." {
				return "", "", false
			}
		}
	}
	return address.Host, object, true
}

func (registry *Registry) ConfigureVertexOutput(outputs map[string]string) error {
	approved := make(map[string]string, len(outputs))
	for ref, raw := range outputs {
		endpoint, err := url.Parse(registry.endpoints[ref])
		_, _, valid := gcsLocation(raw)
		if err != nil || !vertexEndpointPath.MatchString(endpoint.EscapedPath()) || !valid || !strings.HasSuffix(raw, "/") {
			return domain.ErrInvalidInput
		}
		approved[ref] = raw
	}
	registry.vertexOutput = approved
	return nil
}

func (session queuedSession) readVertexObject(ctx context.Context, raw string) (domain.MediaContent, error) {
	approvedBucket, prefix, configured := gcsLocation(session.registry.vertexOutput[session.snapshot.Channel.EndpointRef])
	bucket, object, valid := gcsLocation(raw)
	if !configured || !valid || bucket != approvedBucket || !strings.HasPrefix(object, prefix) || len(object) <= len(prefix) || strings.HasSuffix(object, "/") {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	address := "https://storage.googleapis.com/storage/v1/b/" + bucket + "/o/" + url.PathEscape(object) + "?alt=media"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	request.Header.Set("Authorization", "Bearer "+session.credential)
	data, err := session.registry.readBoundedMediaResponse(request, domain.MaxMediaBytes)
	if err != nil {
		return domain.MediaContent{}, err
	}
	return validateMP4(data)
}

func cloudKeys(value string) (string, string, error) {
	access, secret, found := strings.Cut(value, "|")
	access, secret = strings.TrimSpace(access), strings.TrimSpace(secret)
	if !found || !cloudAccessKey.MatchString(access) || secret == "" || strings.Contains(secret, "|") {
		return "", "", domain.ErrUnavailable
	}
	return access, secret, nil
}

func sha256Hex(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func hmac256(key []byte, value string) []byte {
	signature := hmac.New(sha256.New, key)
	_, _ = signature.Write([]byte(value))
	return signature.Sum(nil)
}

func signJimeng(request *http.Request, body []byte, credential string, now time.Time) error {
	access, secret, err := cloudKeys(credential)
	if err != nil {
		return err
	}
	date := now.UTC().Format("20060102T150405Z")
	digest := sha256Hex(body)
	const signed = "content-type;host;x-content-sha256;x-date"
	canonical := strings.Join([]string{
		request.Method, request.URL.EscapedPath(), request.URL.RawQuery,
		"content-type:application/json\nhost:" + request.URL.Host + "\nx-content-sha256:" + digest + "\nx-date:" + date + "\n",
		signed, digest,
	}, "\n")
	scope := date[:8] + "/cn-north-1/cv/request"
	message := strings.Join([]string{"HMAC-SHA256", date, scope, sha256Hex([]byte(canonical))}, "\n")
	key := []byte(secret)
	for _, part := range strings.Split(scope, "/") {
		key = hmac256(key, part)
	}
	request.Header.Set("X-Date", date)
	request.Header.Set("X-Content-Sha256", digest)
	request.Header.Set("Authorization", "HMAC-SHA256 Credential="+access+"/"+scope+", SignedHeaders="+signed+", Signature="+hex.EncodeToString(hmac256(key, message)))
	return nil
}

func jwtSigningInput(algorithm string, claims map[string]any) string {
	header, _ := json.Marshal(map[string]string{"alg": algorithm, "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	return base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
}

func klingJWT(credential string, now time.Time) (string, error) {
	access, secret, err := cloudKeys(credential)
	if err != nil {
		return "", err
	}
	input := jwtSigningInput("HS256", map[string]any{"iss": access, "exp": now.Unix() + 1800, "nbf": now.Unix() - 5})
	return input + "." + base64.RawURLEncoding.EncodeToString(hmac256([]byte(secret), input)), nil
}

func (session queuedSession) authenticate(ctx context.Context) (queuedSession, error) {
	if session.protocol.id != "vertex-ai" {
		return session, nil
	}
	var account struct {
		Type       string `json:"type"`
		Email      string `json:"client_email"`
		PrivateKey string `json:"private_key"`
	}
	if json.Unmarshal([]byte(session.credential), &account) != nil || account.Type != "service_account" || account.Email == "" {
		return session, domain.ErrUnavailable
	}
	keyBlock, _ := pem.Decode([]byte(account.PrivateKey))
	if keyBlock == nil || keyBlock.Type != "PRIVATE KEY" {
		return session, domain.ErrUnavailable
	}
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	key, valid := parsed.(*rsa.PrivateKey)
	if err != nil || !valid || key.N.BitLen() < 2048 {
		return session, domain.ErrUnavailable
	}
	now := time.Now().Unix()
	const scope = "https://www.googleapis.com/auth/cloud-platform"
	assertion := jwtSigningInput("RS256", map[string]any{"iss": account.Email, "scope": scope, "aud": vertexTokenURL, "iat": now, "exp": now + 3600})
	digest := sha256.Sum256([]byte(assertion))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return session, domain.ErrUnavailable
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion + "." + base64.RawURLEncoding.EncodeToString(signature)}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, vertexTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return session, domain.ErrUnavailable
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := session.registry.readQueuedResponse(request, 64<<10, false)
	if err != nil {
		return session, err
	}
	session.credential = response.text("access_token")
	if !strings.EqualFold(response.text("token_type"), "Bearer") || session.credential == "" || strings.ContainsAny(session.credential, " \t\r\n") {
		return session, domain.ErrUpstreamInvalidResponse
	}
	return session, nil
}

func (session queuedSession) operationResult(ctx context.Context, id string, result providerObject) (domain.MediaContent, error) {
	if result.text("name") != id {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	var done bool
	if result.has("done") && json.Unmarshal(result["done"], &done) != nil {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	if !done {
		return domain.MediaContent{}, nil
	}
	response := result.object("response")
	if session.protocol.id == "vertex-ai" {
		video := firstProviderObject(response.list("videos"))
		if address := video.text("gcsUri"); address != "" {
			return session.readVertexObject(ctx, address)
		}
		encoded := video.text("bytesBase64Encoded")
		if encoded == "" || video.text("mimeType") != "video/mp4" {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		if len(encoded) > base64.StdEncoding.EncodedLen(domain.MaxMediaBytes) {
			return domain.MediaContent{}, domain.ErrMediaTooLarge
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		if len(data) > domain.MaxMediaBytes {
			return domain.MediaContent{}, domain.ErrMediaTooLarge
		}
		return validateMP4(data)
	}
	video := firstProviderObject(response.object("generateVideoResponse").list("generatedVideos")).object("video")
	raw := video.text("uri")
	address, err := url.Parse(raw)
	if err != nil || len(raw) > 8192 || address.User != nil || address.Fragment != "" || address.Opaque != "" ||
		originOf(address) != originOf(session.endpoint) || !googleFilePath.MatchString(address.EscapedPath()) || address.RawQuery != "alt=media" {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	return session.privateVideo(ctx, address.String())
}
