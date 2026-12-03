package postgres

import (
	"context"
	"errors"
	"math"

	"golang-hexagonal-base/internal/modules/core/domain"
	"golang-hexagonal-base/internal/modules/core/ports"
	"golang-hexagonal-base/internal/platform/database"
	"golang-hexagonal-base/internal/platform/database/models"
	"golang-hexagonal-base/internal/platform/database/store"
	apperrors "golang-hexagonal-base/internal/shared/errors"
	"golang-hexagonal-base/internal/shared/pagination"
	"gorm.io/gorm"
)

type UserRepository struct{ uow *store.UnitOfWork }

func NewUserRepository(uow *store.UnitOfWork) ports.UserRepository { return &UserRepository{uow: uow} }

func (r *UserRepository) CreateUser(ctx context.Context, user domain.User) error {
	db, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return err
	}
	row := models.User{ID: user.ID, Name: user.Name, Email: user.Email, CreatedAt: user.CreatedAt}
	if err = db.Create(&row).Error; err != nil {
		classified := database.ClassifyError(ctx, err)
		if errors.Is(classified, apperrors.ErrRepositoryDuplicate) {
			return ports.ErrEmailTaken.Wrap(err)
		}
		return classified
	}
	return nil
}

func (r *UserRepository) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	db, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return domain.User{}, err
	}
	var row models.User
	if err := db.Where("id = ?", id).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.User{}, ports.ErrUserNotFound
		}
		return domain.User{}, database.ClassifyError(ctx, err)
	}
	return domain.User{ID: row.ID, Name: row.Name, Email: row.Email, CreatedAt: row.CreatedAt.UTC()}, nil
}

func (r *UserRepository) ListUsers(ctx context.Context, page, pageSize int) ([]domain.User, error) {
	db, _, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return nil, err
	}
	page, pageSize = pagination.Normalize(page, pageSize)
	if page-1 > math.MaxInt/pageSize {
		return []domain.User{}, nil
	}
	var rows []models.User
	if err := db.Order("id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error; err != nil {
		return nil, database.ClassifyError(ctx, err)
	}
	users := make([]domain.User, 0, len(rows))
	for _, row := range rows {
		users = append(users, domain.User{ID: row.ID, Name: row.Name, Email: row.Email, CreatedAt: row.CreatedAt.UTC()})
	}
	return users, nil
}
