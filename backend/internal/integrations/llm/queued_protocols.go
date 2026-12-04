package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"midr/backend/internal/domain"
)

func (session queuedSession) submitCall(prompt string) (queuedCall, error) {
	model := session.snapshot.UpstreamModel
	call := queuedCall{method: http.MethodPost, path: session.endpoint.Path, body: map[string]any{"model": model, "prompt": prompt}}
	switch session.protocol.id {
	case "agnes-video":
		call.body["mode"], call.body["size"] = "text", "720P"
		call.body["seconds"] = "5"
	case "doubao-video":
		delete(call.body, "prompt")
		call.body["content"] = textParts(prompt)
	case "hailuo":
		if model == "MiniMax-H3" {
			delete(call.body, "prompt")
			call.body["content"], call.body["ratio"] = textParts(prompt), "16:9"
			call.body["duration"], call.body["resolution"] = 5, "768P"
		} else {
			resolution := "720P"
			if domain.Fits(model, "MiniMax-Hailuo-2.3", "MiniMax-Hailuo-2.3-Fast", "MiniMax-Hailuo-02") {
				resolution = "768P"
			}
			call.body["duration"], call.body["resolution"] = 6, resolution
		}
	case "jimeng":
		key := jimengModel(model)
		call.path, call.query = "/", jimengQuery("CVSync2AsyncSubmitTask")
		call.body = map[string]any{"req_key": key, "prompt": prompt}
		if strings.Contains(key, "v30") {
			call.body["frames"] = 121
		}
	case "kling":
		mode := "std"
		if model == "kling-v2-master" {
			mode = "pro"
		}
		call.body = map[string]any{"model_name": model, "prompt": prompt, "duration": "5", "aspect_ratio": "16:9", "mode": mode}
	case "google", "vertex-ai":
		parameters := map[string]any{"numberOfVideos": 1}
		if session.protocol.id == "vertex-ai" {
			parameters = map[string]any{"sampleCount": 1}
			if output := session.registry.vertexOutput[session.snapshot.Channel.EndpointRef]; output != "" {
				parameters["storageUri"] = output
			}
		}
		call.path = session.modelPath() + ":predictLongRunning"
		call.body = map[string]any{"instances": []map[string]string{{"prompt": prompt}}, "parameters": parameters}
	case "vidu":
		resolution := "1080p"
		if strings.HasPrefix(model, "viduq2") {
			resolution = "720p"
		}
		call.body["duration"], call.body["resolution"], call.body["movement_amplitude"] = 5, resolution, "auto"
	case "xai":
		call.body["duration"], call.body["resolution"], call.body["aspect_ratio"] = 5, "480p", "16:9"
	case "incho":
		if utf8.RuneCountInString(prompt) > 1000 {
			return queuedCall{}, domain.ErrInvalidInput
		}
		if model == "incho_music" {
			call.body["model"] = "v4.0"
		}
		call.body["task_type"], call.body["n"] = "normal", 1
	case "sunoapi-music":
		if !strings.HasPrefix(model, "chirp-") {
			model = "chirp-v3-0"
		}
		call.body = map[string]any{"gpt_description_prompt": prompt, "make_instrumental": false, "mv": model}
	case "sunoapi-lyrics":
		call.body = map[string]any{"prompt": prompt}
	}
	return call, nil
}

func textParts(prompt string) []map[string]string {
	return []map[string]string{{"type": "text", "text": prompt}}
}

func (protocol queuedProtocol) probeScope() string {
	switch protocol.id {
	case "agnes-video", "sora", "xai", "new-api-video", "google", "doubao-video", "kling":
		return "connectivity"
	case "vertex-ai":
		return "credential"
	default:
		return "configuration"
	}
}

func (session queuedSession) probe(ctx context.Context) error {
	call := queuedCall{method: http.MethodGet, path: "/v1/models"}
	switch session.protocol.id {
	case "agnes-video", "sora", "xai", "new-api-video":
	case "google":
		call.path, call.query = session.endpoint.Path, url.Values{"pageSize": {"1"}}
	case "doubao-video":
		call.path, call.query = session.endpoint.Path, url.Values{"page_num": {"1"}, "page_size": {"1"}}
	case "kling":
		call.path, call.query = session.endpoint.Path, url.Values{"pageNum": {"1"}, "pageSize": {"1"}}
	case "vertex-ai":
		_, err := session.authenticate(ctx)
		return err
	default:
		submit, err := session.submitCall("MIDR configuration check")
		if err != nil {
			return err
		}
		_, err = session.request(ctx, submit)
		return err
	}
	response, err := session.execute(ctx, call, false)
	if err != nil {
		return err
	}
	return session.checkResponse(response)
}

func jimengModel(model string) string {
	if model == "jimeng_v30_pro" {
		return "jimeng_ti2v_v30_pro"
	}
	return strings.Replace(model, "jimeng_v30", "jimeng_t2v_v30", 1)
}

func jimengQuery(action string) url.Values {
	return url.Values{"Action": {action}, "Version": {"2022-08-31"}}
}

func (session queuedSession) modelPath() string {
	return session.endpoint.Path + "/" + session.snapshot.UpstreamModel
}

func (session queuedSession) validTaskID(id string) bool {
	switch session.protocol.id {
	case "google":
		prefix := "models/" + session.snapshot.UpstreamModel + "/operations/"
		return strings.HasPrefix(id, prefix) && providerTaskID.MatchString(strings.TrimPrefix(id, prefix))
	case "vertex-ai":
		prefix := strings.TrimPrefix(session.modelPath(), "/v1/") + "/operations/"
		return strings.HasPrefix(id, prefix) && providerTaskID.MatchString(strings.TrimPrefix(id, prefix))
	default:
		return providerTaskID.MatchString(id)
	}
}

func (session queuedSession) resultID(result providerObject) string {
	switch session.protocol.id {
	case "agnes-video":
		return firstText(result.identifier("video_id"), result.identifier("id"), result.identifier("task_id"))
	case "google", "vertex-ai":
		return result.text("name")
	case "hailuo", "vidu":
		return result.identifier("task_id")
	case "jimeng", "kling":
		return result.object("data").identifier("task_id")
	case "sora", "new-api-video":
		return firstText(result.identifier("id"), result.identifier("task_id"))
	case "xai":
		return result.text("request_id")
	case "sunoapi-music", "sunoapi-lyrics":
		return result.identifier("data")
	default:
		return result.identifier("id")
	}
}

func firstText(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (session queuedSession) checkResponse(result providerObject) error {
	failed := result.has("error")
	switch session.protocol.id {
	case "hailuo":
		base := result.object("base_resp")
		failed = failed || base.has("status_code") && string(base["status_code"]) != "0"
	case "jimeng":
		failed = failed || result.has("code") && string(result["code"]) != "10000" || result.object("ResponseMetadata").has("Error")
	case "kling":
		failed = failed || result.has("code") && string(result["code"]) != "0"
	case "vidu":
		failed = failed || result.text("state") == "failed"
	case "incho":
		detail := strings.TrimSpace(string(result["detail"]))
		failed = failed || (detail != "" && detail != `null` && detail != `""` && detail != `[]` && detail != `{}`)
	case "sunoapi-music", "sunoapi-lyrics":
		failed = failed || result.has("code") && result.text("code") != "success"
	}
	if failed {
		return domain.ErrUpstreamRejected
	}
	return nil
}

func (session queuedSession) pollCall(id string) queuedCall {
	call := queuedCall{method: http.MethodGet, path: session.endpoint.Path + "/" + id}
	switch session.protocol.id {
	case "agnes-video":
		call.path, call.query = "/agnesapi", url.Values{"video_id": {id}, "model_name": {session.snapshot.UpstreamModel}}
	case "google":
		call.path = strings.TrimSuffix(session.endpoint.Path, "models") + id
	case "hailuo":
		if session.snapshot.UpstreamModel == "MiniMax-H3" {
			call.path = "/v2/query/video_generation/" + id
		} else {
			call.path, call.query = "/v1/query/video_generation", url.Values{"task_id": {id}}
		}
	case "jimeng":
		call.method, call.path, call.query = http.MethodPost, "/", jimengQuery("CVSync2AsyncGetResult")
		call.body = map[string]any{"req_key": jimengModel(session.snapshot.UpstreamModel), "task_id": id}
	case "vertex-ai":
		call.method, call.path = http.MethodPost, session.modelPath()+":fetchPredictOperation"
		call.body = map[string]any{"operationName": id}
	case "vidu":
		call.path = "/ent/v2/tasks/" + id + "/creations"
	case "xai":
		call.path = "/v1/videos/" + id
	case "incho":
		call.path, call.query = "/api/v1/task/query", url.Values{"task_id": {id}}
	case "sunoapi-music", "sunoapi-lyrics":
		call.method, call.path = http.MethodPost, "/suno/fetch"
		call.body = map[string]any{"ids": []string{id}}
	}
	return call
}

func mediaProgress(status string, success ...string) (bool, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	if domain.Fits(status, success...) {
		return true, nil
	}
	if domain.Fits(status, "failed", "fail", "failure", "canceled", "cancelled", "expired", "not_found", "error") {
		return false, domain.ErrUpstreamRejected
	}
	if domain.Fits(status, "pending", "processing", "queued", "running", "submitted", "in_progress", "in_queue", "generating", "preparing", "queueing", "not_start", "stream", "") {
		return false, nil
	}
	return false, domain.ErrMediaQueryRetry
}

func (session queuedSession) pollResult(ctx context.Context, id string, result providerObject) (domain.MediaContent, error) {
	var address, status string
	success := []string{"completed", "succeeded", "success"}
	switch session.protocol.id {
	case "google", "vertex-ai":
		return session.operationResult(ctx, id, result)
	case "hailuo":
		return session.hailuoResult(ctx, id, result)
	case "incho":
		return session.inchoResult(ctx, result)
	case "sunoapi-music", "sunoapi-lyrics":
		return session.sunoResult(ctx, id, result)
	case "agnes-video":
		if returned := session.resultID(result); returned != "" && returned != id {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		address, status = result.text("url"), result.text("status")
	case "doubao-video":
		if returned := result.identifier("id"); returned != "" && returned != id {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		address, status = result.object("content").text("video_url"), result.text("status")
	case "jimeng":
		data := result.object("data")
		address, status, success = data.text("video_url"), data.text("status"), []string{"done"}
	case "kling":
		data := result.object("data")
		if returned := data.identifier("task_id"); returned != "" && returned != id {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		address, status = firstProviderObject(data.object("task_result").list("videos")).text("url"), data.text("task_status")
		success = append(success, "succeed")
	case "sora", "new-api-video":
		if returned := session.resultID(result); returned != "" && returned != id {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		ready, err := mediaProgress(result.text("status"), success...)
		if !ready || err != nil {
			return domain.MediaContent{}, err
		}
		endpoint := *session.endpoint
		endpoint.Path, endpoint.RawPath = "/v1/videos/"+id+"/content", ""
		return session.privateVideo(ctx, endpoint.String())
	case "vidu":
		address, status = firstProviderObject(result.list("creations")).text("url"), result.text("state")
	case "xai":
		address, status, success = result.object("video").text("url"), result.text("status"), []string{"done"}
	}
	ready, err := mediaProgress(status, success...)
	if !ready || err != nil {
		return domain.MediaContent{}, err
	}
	return session.publicAsset(ctx, address)
}

func (session queuedSession) hailuoResult(ctx context.Context, id string, result providerObject) (domain.MediaContent, error) {
	if session.snapshot.UpstreamModel == "MiniMax-H3" {
		task := result.object("task")
		ready, err := mediaProgress(task.text("status"), "succeeded")
		if !ready || err != nil {
			return domain.MediaContent{}, err
		}
		return session.publicAsset(ctx, task.object("content").text("url"))
	}
	ready, err := mediaProgress(result.text("status"), "success")
	if !ready || err != nil {
		return domain.MediaContent{}, err
	}
	if taskID := result.identifier("task_id"); taskID != "" && taskID != id {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	file := result.identifier("file_id")
	if !providerTaskID.MatchString(file) {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	response, err := session.execute(ctx, queuedCall{method: http.MethodGet, path: "/v1/files/retrieve", query: url.Values{"file_id": {file}}}, false)
	if err != nil {
		return domain.MediaContent{}, err
	}
	if err := session.checkResponse(response); err != nil {
		return domain.MediaContent{}, err
	}
	return session.publicAsset(ctx, response.object("file").text("download_url"))
}

func (session queuedSession) inchoResult(ctx context.Context, result providerObject) (domain.MediaContent, error) {
	var address string
	choices := result.list("choices")
	if len(choices) == 0 {
		return domain.MediaContent{}, nil
	}
	for _, choice := range choices {
		status := choice.text("status")
		if domain.Fits(status, "fail", "cancelled", "canceled") {
			continue
		}
		if status != "complete" && status != "done" {
			return domain.MediaContent{}, nil
		}
		address = firstText(address, strings.TrimSpace(choice.text("audio_url")))
	}
	if address == "" {
		return domain.MediaContent{}, domain.ErrUpstreamRejected
	}
	return session.publicAsset(ctx, address)
}

func (session queuedSession) sunoResult(ctx context.Context, id string, result providerObject) (domain.MediaContent, error) {
	for _, item := range result.list("data") {
		if item.identifier("task_id") != id {
			continue
		}
		ready, err := mediaProgress(item.text("status"), "success")
		if !ready || err != nil {
			return domain.MediaContent{}, err
		}
		data := item["data"]
		if nested := item.object("data"); nested.has("data") && nested.identifier("task_id") == id {
			data = nested["data"]
		}
		var clips []providerObject
		if json.Unmarshal(data, &clips) != nil {
			var clip providerObject
			if json.Unmarshal(data, &clip) != nil || clip == nil {
				return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
			}
			clips = []providerObject{clip}
		}
		if session.protocol.id == "sunoapi-lyrics" {
			var verses []string
			for _, clip := range clips {
				if text := strings.TrimSpace(clip.text("text")); text != "" {
					if title := strings.TrimSpace(clip.text("title")); title != "" {
						text = title + "\n" + text
					}
					verses = append(verses, text)
				}
			}
			return lyricsAsset(strings.Join(verses, "\n\n"))
		}
		for _, clip := range clips {
			if address := strings.TrimSpace(clip.text("audio_url")); address != "" {
				return session.publicAsset(ctx, address)
			}
		}
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	return domain.MediaContent{}, nil
}
