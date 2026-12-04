package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"midr/backend/internal/domain"
)

type MediaTaskStore interface {
	EnqueueMediaTask(context.Context, domain.Session, string, string, string, []byte, func(domain.Channel) bool) (domain.MediaTask, error)
	MediaTasks(context.Context, domain.Session) ([]domain.MediaTask, error)
	MediaTask(context.Context, domain.Session, string) (domain.MediaTask, error)
	CancelMediaTask(context.Context, domain.Session, string) (domain.MediaTask, error)
	ClaimMediaTask(context.Context) (domain.MediaTaskWork, error)
	ReapMediaTasks(context.Context) error
	PurgeMediaTasks(context.Context) error
	MediaWorkAuthorized(context.Context, domain.MediaTaskWork) (bool, error)
	UpdateMediaTask(context.Context, domain.MediaTaskWork, domain.MediaTaskStep) error
	PublishMediaTask(context.Context, domain.MediaTaskWork, domain.MediaContent) error
}

type AsyncMediaAdapter interface {
	SubmitMediaTask(context.Context, domain.ModelSnapshot, string) (string, error)
	PollMediaTask(context.Context, domain.ModelSnapshot, string) (domain.MediaContent, error)
}

type MediaTaskService struct {
	Models  *ModelService
	Store   MediaTaskStore
	Adapter AsyncMediaAdapter
}

func asyncMediaCapability(capability string) bool {
	return domain.Fits(capability, "async-image", "async-video", "async-audio", "async-lyrics")
}

var mediaIdempotencyKey = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func (tasks *MediaTaskService) Enqueue(ctx context.Context, actor domain.Session, alias, prompt, key string) (domain.MediaTask, error) {
	prompt = strings.TrimSpace(prompt)
	if !validMediaInput(alias, prompt) || !mediaIdempotencyKey.MatchString(key) {
		return domain.MediaTask{}, domain.ErrInvalidInput
	}
	input := sha256.Sum256([]byte(alias + "\x00" + prompt))
	return tasks.Store.EnqueueMediaTask(ctx, actor, alias, prompt, key, input[:], func(channel domain.Channel) bool {
		return asyncMediaCapability(tasks.Models.Capability(channel.AdapterID)) && tasks.Models.Adapters.Configured(channel)
	})
}

func (tasks *MediaTaskService) Options(ctx context.Context, actor domain.Session) ([]domain.MediaModel, error) {
	options, err := tasks.Models.Store.Options(ctx, actor.Organization)
	if err != nil {
		return nil, err
	}
	items := make([]domain.MediaModel, 0)
	for _, option := range options {
		if capability := tasks.Models.Capability(option.AdapterID); asyncMediaCapability(capability) {
			items = append(items, domain.MediaModel{Alias: option.Alias, Capability: capability})
		}
	}
	return items, nil
}

func (tasks *MediaTaskService) RunWorker(ctx context.Context) {
	wake := time.NewTicker(time.Second)
	cleanup := time.NewTicker(time.Minute)
	defer wake.Stop()
	defer cleanup.Stop()
	for {
		if err := tasks.ProcessOne(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("media worker step failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-cleanup.C:
			storage, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := tasks.Store.PurgeMediaTasks(storage)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.Warn("media task cleanup failed")
			}
		case <-wake.C:
		}
	}
}

func (tasks *MediaTaskService) ProcessOne(ctx context.Context) error {
	storage, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := tasks.Store.ReapMediaTasks(storage); err != nil {
		return err
	}
	work, err := tasks.Store.ClaimMediaTask(storage)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	snapshot, err := tasks.Models.Store.Snapshot(storage, work.Actor.Organization, work.RevisionID)
	if err != nil {
		return err
	}
	allowed, err := tasks.Store.MediaWorkAuthorized(storage, work)
	if err != nil {
		return err
	}
	if !allowed {
		return tasks.Store.UpdateMediaTask(storage, work, domain.MediaTaskStep{State: "failed", ErrorCode: "AUTHORIZATION_REVOKED"})
	}
	if !snapshot.Channel.Enabled || !asyncMediaCapability(tasks.Models.Capability(snapshot.Channel.AdapterID)) || !tasks.Models.Adapters.Configured(snapshot.Channel) {
		return tasks.Store.UpdateMediaTask(storage, work, domain.MediaTaskStep{State: "failed", ErrorCode: "MODEL_UNAVAILABLE"})
	}
	cancel()
	timeout := min(30*time.Second, time.Duration(snapshot.Channel.TimeoutMS)*time.Millisecond)
	upstream, cancelUpstream := context.WithTimeout(ctx, min(timeout, time.Until(work.Deadline)))
	defer cancelUpstream()
	if work.State == "submitting" {
		id, err := tasks.Adapter.SubmitMediaTask(upstream, snapshot, work.Prompt)
		cancelUpstream()
		return tasks.recordSubmission(ctx, work, id, err)
	}
	content, err := tasks.Adapter.PollMediaTask(upstream, snapshot, work.UpstreamID)
	cancelUpstream()
	return tasks.recordPoll(ctx, work, content, err)
}

func (tasks *MediaTaskService) recordSubmission(ctx context.Context, work domain.MediaTaskWork, id string, err error) error {
	step := domain.MediaTaskStep{State: "polling", UpstreamID: id, Delay: time.Second}
	switch {
	case errors.Is(err, domain.ErrMediaSubmissionUnknown), errors.Is(err, domain.ErrUpstreamTimeout), err == nil && id == "":
		step = domain.MediaTaskStep{State: "unknown", ErrorCode: "SUBMISSION_UNKNOWN"}
	case err != nil:
		step = domain.MediaTaskStep{State: "failed", ErrorCode: ModelErrorCode(err)}
	}
	storage, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return tasks.Store.UpdateMediaTask(storage, work, step)
}

func (tasks *MediaTaskService) recordPoll(ctx context.Context, work domain.MediaTaskWork, content domain.MediaContent, err error) error {
	storage, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err == nil && len(content.Bytes) > 0 {
		publishError := tasks.Store.PublishMediaTask(storage, work, content)
		if publishError == nil {
			return nil
		}
		code := "STORAGE_UNAVAILABLE"
		switch {
		case errors.Is(publishError, domain.ErrUnauthenticated):
			code = "AUTHORIZATION_REVOKED"
		case errors.Is(publishError, domain.ErrConflict):
			code = "MODEL_UNAVAILABLE"
		}
		failure, cancelFailure := context.WithTimeout(ctx, 3*time.Second)
		defer cancelFailure()
		return tasks.Store.UpdateMediaTask(failure, work, domain.MediaTaskStep{State: "failed", ErrorCode: code})
	}
	if err == nil || errors.Is(err, domain.ErrMediaQueryRetry) || errors.Is(err, domain.ErrUpstreamTimeout) || errors.Is(err, domain.ErrUpstreamRateLimited) {
		delay := min(30*time.Second, time.Second<<min(work.Polls, 5))
		return tasks.Store.UpdateMediaTask(storage, work, domain.MediaTaskStep{State: "polling", UpstreamID: work.UpstreamID, Delay: delay})
	}
	code := ModelErrorCode(err)
	if errors.Is(err, domain.ErrMediaTooLarge) {
		code = "MEDIA_TOO_LARGE"
	}
	return tasks.Store.UpdateMediaTask(storage, work, domain.MediaTaskStep{State: "failed", ErrorCode: code})
}
