-- Expand tenant control-plane constraints, indexes, and the privileged
-- backfill mapping table before reconciling existing resource rows.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema()
          AND t.relname = 'tenant_memberships'
          AND c.conname = 'fk_tenant_memberships_tenant'
    ) THEN
        ALTER TABLE tenant_memberships
            ADD CONSTRAINT fk_tenant_memberships_tenant
            FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema()
          AND t.relname = 'tenant_memberships'
          AND c.conname = 'fk_tenant_memberships_user'
    ) THEN
        ALTER TABLE tenant_memberships
            ADD CONSTRAINT fk_tenant_memberships_user
            FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE RESTRICT;
    END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX IF NOT EXISTS idx_tenant_memberships_active_owner
    ON tenant_memberships (tenant_id)
    WHERE role = 'owner' AND status = 'active';

CREATE INDEX IF NOT EXISTS idx_tenant_memberships_user_status
    ON tenant_memberships (user_id, status);

CREATE TABLE IF NOT EXISTS tenant_backfill_mappings (
    id bigserial PRIMARY KEY,
    resource_table text NOT NULL,
    record_id text NOT NULL,
    tenant_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_tenant_backfill_mappings_lookup
    ON tenant_backfill_mappings (resource_table, record_id);

-- +goose Down
DROP TABLE IF EXISTS tenant_backfill_mappings;
DROP INDEX IF EXISTS idx_tenant_memberships_user_status;
DROP INDEX IF EXISTS idx_tenant_memberships_active_owner;
ALTER TABLE tenant_memberships DROP CONSTRAINT IF EXISTS fk_tenant_memberships_user;
ALTER TABLE tenant_memberships DROP CONSTRAINT IF EXISTS fk_tenant_memberships_tenant;
