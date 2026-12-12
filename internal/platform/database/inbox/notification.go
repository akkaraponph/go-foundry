package inbox

import (
	"context"

	"go-foundry/internal/platform/database"
	"go-foundry/internal/platform/database/models"
	"go-foundry/internal/platform/database/store"
	"go-foundry/internal/shared/helpers"

	"gorm.io/gorm/clause"
)

// InsertNotification joins the originating transaction. Only a resource ID
// is copied into the inbox, never the contents of a tenant resource.
func InsertNotification(ctx context.Context, uow *store.UnitOfWork, n models.Notification) error {
	db, ok, e := store.Work(ctx, uow.DB())
	if e != nil {
		return e
	}
	if !ok {
		return store.ErrMissingControlTx
	}
	n.ID = helpers.WithIDGenerator()
	return database.ClassifyError(ctx, db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "recipient_id"}, {Name: "type"}, {Name: "event_id"}}, DoNothing: true}).Create(&n).Error)
}
