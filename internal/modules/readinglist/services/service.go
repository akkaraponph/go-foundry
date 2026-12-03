package services

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"golang-hexagonal-base/internal/modules/readinglist/domain"
	"golang-hexagonal-base/internal/modules/readinglist/ports"
	"golang-hexagonal-base/internal/shared/pagination"

	"github.com/samber/mo"
)

var _ ports.ItemService = (*Service)(nil)

// Service implements the reading list item use cases.
type Service struct {
	repo ports.ItemRepository
}

func NewService(repo ports.ItemRepository) ports.ItemService {
	return &Service{repo: repo}
}

func (s *Service) Create(ctx context.Context, input ports.ItemInput) mo.Result[domain.Item] {
	if err := ctx.Err(); err != nil {
		return mo.Err[domain.Item](err)
	}
	record, err := domain.NewItem(rand.Text(), input.Title, input.URL, input.Read, time.Now())
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.TupleToResult(record, s.repo.Create(ctx, record))
}

func (s *Service) GetByID(ctx context.Context, id string) mo.Result[domain.Item] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[domain.Item](domain.ErrInvalidItemID)
	}
	return mo.TupleToResult(s.repo.GetByID(ctx, id))
}

func (s *Service) List(ctx context.Context, page, pageSize int) mo.Result[[]domain.Item] {
	page, pageSize = pagination.Normalize(page, pageSize)
	return mo.TupleToResult(s.repo.List(ctx, page, pageSize))
}

func (s *Service) Update(ctx context.Context, id string, input ports.ItemInput) mo.Result[domain.Item] {
	existing, err := s.GetByID(ctx, id).Get()
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	record, err := domain.NewItem(existing.ID, input.Title, input.URL, input.Read, existing.CreatedAt)
	if err != nil {
		return mo.Err[domain.Item](err)
	}
	return mo.TupleToResult(record, s.repo.Update(ctx, record))
}

func (s *Service) Delete(ctx context.Context, id string) mo.Result[struct{}] {
	id = strings.TrimSpace(id)
	if id == "" {
		return mo.Err[struct{}](domain.ErrInvalidItemID)
	}
	return mo.TupleToResult(struct{}{}, s.repo.Delete(ctx, id))
}
