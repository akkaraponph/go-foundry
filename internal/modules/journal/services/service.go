package services

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"golang-hexagonal-base/internal/modules/journal/domain"
	"golang-hexagonal-base/internal/modules/journal/ports"
	"golang-hexagonal-base/internal/shared/pagination"

	"github.com/samber/mo"
)

var _ ports.EntryService = (*Service)(nil)

// Service implements the journal entry use cases.
type Service struct {
	repo ports.EntryRepository
}

func NewService(repo ports.EntryRepository) ports.EntryService {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, input ports.EntryInput) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	record, err := domain.NewEntry(rand.Text(), input.Title, input.Body, time.Now())
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.TupleToResult(record, s.repo.Create(ctx, record))
}

func (s *Service) GetByID(ctx context.Context, id string) mo.Result[domain.Entry] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Entry](domain.ErrInvalidEntryID)
	}
	return mo.TupleToResult(s.repo.GetByID(ctx, id))
}

func (s *Service) List(ctx context.Context, page, pageSize int) mo.Result[[]domain.Entry] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.List(ctx, page, pageSize))
}

func (s *Service) Update(ctx context.Context, id string, input ports.EntryInput) mo.Result[domain.Entry] {
	existing, err := s.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	record, err := domain.NewEntry(existing.ID, input.Title, input.Body, existing.CreatedAt)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.TupleToResult(record, s.repo.Update(ctx, record))
}

func (s *Service) Delete(ctx context.Context, id string) mo.Result[struct{}] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](domain.ErrInvalidEntryID)
	}
	return mo.TupleToResult(struct{}{}, s.repo.Delete(ctx, id))
}
