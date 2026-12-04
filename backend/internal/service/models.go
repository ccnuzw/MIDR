package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"midr/backend/internal/domain"
)

type ModelStore interface {
	Channels(context.Context, string) ([]domain.Channel, error)
	Models(context.Context, string) ([]domain.Model, error)
	AddChannel(context.Context, domain.Session, domain.Channel, string) (domain.Channel, error)
	ChannelState(context.Context, domain.Session, string, bool, string) error
	AddModel(context.Context, domain.Session, domain.Model, string) (domain.Model, error)
	Snapshot(context.Context, string, string) (domain.ModelSnapshot, error)
	ResolveModel(context.Context, domain.Session, string) (domain.ModelSnapshot, error)
	MemberAuthorized(context.Context, string, string, int64) (bool, error)
	Options(context.Context, string) ([]domain.ModelOption, error)
	RecordModelTest(context.Context, domain.Session, string, domain.ModelTest) (domain.ModelTest, error)
	ActivateModel(context.Context, domain.Session, string, string, string, string) error
}

type TextAdapters interface {
	Catalog() []domain.AdapterInfo
	Approved(domain.Channel) bool
	Configured(domain.Channel) bool
	Probe(context.Context, domain.ModelSnapshot) error
	Complete(context.Context, domain.ModelSnapshot, []domain.TextMessage, int) (domain.TextResult, error)
}

type ModelService struct {
	Store    ModelStore
	Adapters TextAdapters
}

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

func (models *ModelService) Capability(adapter string) string {
	for _, descriptor := range models.Adapters.Catalog() {
		if descriptor.ID == adapter && len(descriptor.Capabilities) == 1 {
			return descriptor.Capabilities[0]
		}
	}
	return ""
}

func (models *ModelService) CreateChannel(ctx context.Context, actor domain.Session, input domain.Channel, requestID string) (domain.Channel, error) {
	if !keyPattern.MatchString(input.Key) || input.TimeoutMS < 100 || input.TimeoutMS > 120000 ||
		(input.EndpointRef != "" && !keyPattern.MatchString(input.EndpointRef)) || (input.CredentialRef != "" && !keyPattern.MatchString(input.CredentialRef)) ||
		!models.Adapters.Approved(input) {
		return domain.Channel{}, domain.ErrInvalidInput
	}
	created, err := models.Store.AddChannel(ctx, actor, input, requestID)
	created.Configured = models.Adapters.Configured(created)
	return created, err
}

func (models *ModelService) CreateModel(ctx context.Context, actor domain.Session, input domain.Model, requestID string) (domain.Model, error) {
	input.UpstreamModel = strings.TrimSpace(input.UpstreamModel)
	if !keyPattern.MatchString(input.Alias) || input.ChannelRevisionID == "" || len(input.UpstreamModel) == 0 || len(input.UpstreamModel) > 256 ||
		strings.ContainsRune(input.UpstreamModel, 0) || input.MaxOutputTokens < 1 || input.MaxOutputTokens > 32768 {
		return domain.Model{}, domain.ErrInvalidInput
	}
	return models.Store.AddModel(ctx, actor, input, requestID)
}

func (models *ModelService) Test(ctx context.Context, actor domain.Session, id, requestID string) (domain.ModelTest, error) {
	if actor.Role != "owner" {
		return domain.ModelTest{}, domain.ErrForbidden
	}
	snapshot, err := models.Store.Snapshot(ctx, actor.Organization, id)
	if err != nil {
		return domain.ModelTest{}, err
	}
	allowed, err := models.Store.MemberAuthorized(ctx, actor.Organization, actor.ID, actor.AuthVersion)
	if err != nil || !allowed {
		if err == nil {
			err = domain.ErrForbidden
		}
		return domain.ModelTest{}, err
	}
	started := time.Now()
	err = models.Adapters.Probe(ctx, snapshot)
	result := domain.ModelTest{State: "passed", LatencyMS: time.Since(started).Milliseconds(), RequestID: requestID}
	if err != nil {
		result.State = "failed"
		result.ErrorCode = ModelErrorCode(err)
	}
	result, saveError := models.Store.RecordModelTest(ctx, actor, id, result)
	if saveError != nil {
		return result, saveError
	}
	return result, err
}

func ModelErrorCode(err error) string {
	switch {
	case errors.Is(err, domain.ErrUpstreamTimeout):
		return "UPSTREAM_TIMEOUT"
	case errors.Is(err, domain.ErrUpstreamRateLimited):
		return "UPSTREAM_RATE_LIMITED"
	case errors.Is(err, domain.ErrUpstreamRejected):
		return "UPSTREAM_REJECTED"
	case errors.Is(err, domain.ErrUpstreamInvalidResponse):
		return "UPSTREAM_INVALID_RESPONSE"
	default:
		return "UNAVAILABLE"
	}
}
