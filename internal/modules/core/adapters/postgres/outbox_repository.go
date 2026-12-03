package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"go-foundry/internal/modules/core/domain/events"
	"go-foundry/internal/modules/core/ports"
	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
)

type OutboxRepository struct{ uow *store.UnitOfWork }

func NewOutboxRepository(uow *store.UnitOfWork) ports.UserCreatedOutboxRepository {
	return &OutboxRepository{uow: uow}
}

func (r *OutboxRepository) CreateUserCreatedOutbox(ctx context.Context, event events.UserCreatedOutbox) error {
	if event.EventID == "" || event.UserID == "" || event.OccurredAt.IsZero() {
		return errors.New("create user-created outbox event: invalid event")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	db, inTx, err := store.Work(ctx, r.uow.DB())
	if err != nil {
		return err
	}
	if !inTx {
		return store.ErrMissingControlTx
	}
	payload, err := json.Marshal(struct {
		UserID string `json:"user_id"`
	}{UserID: event.UserID})
	if err != nil {
		return fmt.Errorf("encode user-created outbox payload: %w", err)
	}
	row := models.OutboxEvent{
		EventID: event.EventID, EventType: events.UserCreatedType,
		OccurredAt: event.OccurredAt.UTC(), Payload: payload,
	}
	if err := db.Create(&row).Error; err != nil {
		return database.ClassifyError(ctx, err)
	}
	return nil
}
