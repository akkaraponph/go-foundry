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

// Service implements the journal entry use cases.
type Service struct {
	repo ports.EntryRepository
}

func NewService(repo ports.EntryRepository) ports.EntryService {
	return &Service{repo: repo}
}

func (s *Service) CreateJournalEntry(ctx context.Context, input ports.EntryInput) mo.Result[domain.Entry] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Entry](err)
	}
	record, err := domain.NewEntry(rand.Text(), input.Title, input.Body, time.Now())
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.TupleToResult(record, s.repo.CreateJournalEntry(ctx, record))
}

func (s *Service) GetJournalEntryByID(ctx context.Context, id string) mo.Result[domain.Entry] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Entry](domain.ErrInvalidEntryID)
	}
	return mo.TupleToResult(s.repo.GetJournalEntryByID(ctx, id))
}

func (s *Service) ListJournalEntries(ctx context.Context, page, pageSize int) mo.Result[[]domain.Entry] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.ListJournalEntries(ctx, page, pageSize))
}

func (s *Service) UpdateJournalEntry(ctx context.Context, id string, input ports.EntryInput) mo.Result[domain.Entry] {
	existing, err := s.GetJournalEntryByID(ctx, id).Get()
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	record, err := domain.NewEntry(existing.ID, input.Title, input.Body, existing.CreatedAt)
	if err != nil {
		return mo.Err[domain.Entry](err)
	}
	return mo.TupleToResult(record, s.repo.UpdateJournalEntry(ctx, record))
}

func (s *Service) DeleteJournalEntry(ctx context.Context, id string) mo.Result[struct{}] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](domain.ErrInvalidEntryID)
	}
	return mo.TupleToResult(struct{}{}, s.repo.DeleteJournalEntry(ctx, id))
}
