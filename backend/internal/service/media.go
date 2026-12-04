package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"midr/backend/internal/domain"
)

type MediaStore interface {
	PublishMedia(context.Context, domain.Session, domain.ModelSnapshot, domain.MediaContent) (domain.MediaAsset, error)
	ListMedia(context.Context, domain.Session) ([]domain.MediaAsset, error)
	ReadMedia(context.Context, domain.Session, string) (domain.MediaContent, error)
	DeleteMedia(context.Context, domain.Session, string) error
}

type MediaGenerator interface {
	GenerateMedia(context.Context, domain.ModelSnapshot, string) (domain.MediaContent, error)
}

type MediaService struct {
	Models    *ModelService
	Store     MediaStore
	Generator MediaGenerator
}

func (media *MediaService) Options(ctx context.Context, actor domain.Session) ([]domain.MediaModel, error) {
	options, err := media.Models.Store.Options(ctx, actor.Organization)
	if err != nil {
		return nil, err
	}
	items := make([]domain.MediaModel, 0)
	for _, option := range options {
		capability := media.Models.Capability(option.AdapterID)
		if domain.Fits(capability, "image", "audio") {
			items = append(items, domain.MediaModel{Alias: option.Alias, Capability: capability})
		}
	}
	return items, nil
}

func (media *MediaService) Generate(ctx context.Context, actor domain.Session, alias, prompt string) (domain.MediaAsset, error) {
	prompt = strings.TrimSpace(prompt)
	if !validMediaInput(alias, prompt) {
		return domain.MediaAsset{}, domain.ErrInvalidInput
	}
	snapshot, err := media.Models.Store.ResolveModel(ctx, actor, alias)
	if err != nil {
		return domain.MediaAsset{}, err
	}
	if !snapshot.Channel.Enabled || !domain.Fits(media.Models.Capability(snapshot.Channel.AdapterID), "image", "audio") {
		return domain.MediaAsset{}, domain.ErrConflict
	}
	content, err := media.Generator.GenerateMedia(ctx, snapshot, prompt)
	if err != nil {
		return domain.MediaAsset{}, err
	}
	storage, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return media.Store.PublishMedia(storage, actor, snapshot, content)
}

func validMediaInput(alias, prompt string) bool {
	return keyPattern.MatchString(alias) && prompt != "" && utf8.ValidString(prompt) && utf8.RuneCountInString(prompt) <= 3000 && !strings.ContainsRune(prompt, 0)
}
