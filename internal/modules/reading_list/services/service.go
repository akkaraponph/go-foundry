package services

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"golang-hexagonal-base/internal/modules/reading_list/domain"
	"golang-hexagonal-base/internal/modules/reading_list/ports"
	"golang-hexagonal-base/internal/shared/pagination"

	"github.com/samber/mo"
)

// Service implements the reading list item use cases.
type Service struct {
	repo ports.ItemRepository
}

func NewService(repo ports.ItemRepository) ports.ItemService {
	return &Service{repo: repo}
}

func (s *Service) CreateReadingListItem(ctx context.Context, input ports.ItemInput) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	record, err := domain.NewItem(rand.Text(), input.Title, input.URL, input.Read, time.Now())
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.TupleToResult(record, s.repo.CreateReadingListItem(ctx, record))
}

func (s *Service) GetReadingListItemByID(ctx context.Context, id string) mo.Result[domain.Item] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Item](domain.ErrInvalidItemID)
	}
	return mo.TupleToResult(s.repo.GetReadingListItemByID(ctx, id))
}

func (s *Service) ListReadingListItems(ctx context.Context, page, pageSize int) mo.Result[[]domain.Item] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.ListReadingListItems(ctx, page, pageSize))
}

func (s *Service) UpdateReadingListItem(ctx context.Context, id string, input ports.ItemInput) mo.Result[domain.Item] {
	existing, err := s.GetReadingListItemByID(ctx, id).Get()
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	record, err := domain.NewItem(existing.ID, input.Title, input.URL, input.Read, existing.CreatedAt)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.TupleToResult(record, s.repo.UpdateReadingListItem(ctx, record))
}

func (s *Service) DeleteReadingListItem(ctx context.Context, id string) mo.Result[struct{}] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](domain.ErrInvalidItemID)
	}
	return mo.TupleToResult(struct{}{}, s.repo.DeleteReadingListItem(ctx, id))
}
