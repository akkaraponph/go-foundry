-- Reconcile existing resource rows from validated mappings and finalize
-- non-null tenant foreign keys and (tenant_id, id) indexes.

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
    bad_table text;
    dup_table text;
    dup_id text;
    bad_tenant text;
    missing_rec text;
    conflict_rec text;
    unmapped_count bigint;
BEGIN
    SELECT m.resource_table
    INTO bad_table
    FROM tenant_backfill_mappings m
    WHERE m.resource_table NOT IN ('reading_list_items', 'todos', 'journal_entries')
    LIMIT 1;
    IF bad_table IS NOT NULL THEN
        RAISE EXCEPTION 'invalid backfill resource_table: %', bad_table;
    END IF;

    IF EXISTS (
        SELECT 1
        FROM tenant_backfill_mappings m
        WHERE btrim(m.record_id) = '' OR btrim(m.tenant_id) = ''
    ) THEN
        RAISE EXCEPTION 'backfill mappings must not contain blank record_id or tenant_id';
    END IF;

    SELECT m.resource_table, m.record_id
    INTO dup_table, dup_id
    FROM tenant_backfill_mappings m
    GROUP BY m.resource_table, m.record_id
    HAVING count(*) > 1
    LIMIT 1;
    IF dup_table IS NOT NULL THEN
        RAISE EXCEPTION 'conflicting or duplicate backfill mapping for %.%', dup_table, dup_id;
    END IF;

    SELECT m.tenant_id
    INTO bad_tenant
    FROM tenant_backfill_mappings m
    WHERE NOT EXISTS (
        SELECT 1
        FROM tenants t
        JOIN tenant_memberships tm ON tm.tenant_id = t.id
        JOIN users u ON u.id = tm.user_id
        WHERE t.id = m.tenant_id
          AND t.status = 'active'
          AND tm.role = 'owner'
          AND tm.status = 'active'
    )
    LIMIT 1;
    IF bad_tenant IS NOT NULL THEN
        RAISE EXCEPTION 'backfill target tenant % is missing, inactive, or lacks a provisioned active owner', bad_tenant;
    END IF;

    SELECT m.record_id
    INTO missing_rec
    FROM tenant_backfill_mappings m
    WHERE m.resource_table = 'reading_list_items'
      AND NOT EXISTS (SELECT 1 FROM reading_list_items r WHERE r.id = m.record_id)
    LIMIT 1;
    IF missing_rec IS NOT NULL THEN
        RAISE EXCEPTION 'backfill mapping references missing reading_list_items.%', missing_rec;
    END IF;

    SELECT m.record_id
    INTO missing_rec
    FROM tenant_backfill_mappings m
    WHERE m.resource_table = 'todos'
      AND NOT EXISTS (SELECT 1 FROM todos r WHERE r.id = m.record_id)
    LIMIT 1;
    IF missing_rec IS NOT NULL THEN
        RAISE EXCEPTION 'backfill mapping references missing todos.%', missing_rec;
    END IF;

    SELECT m.record_id
    INTO missing_rec
    FROM tenant_backfill_mappings m
    WHERE m.resource_table = 'journal_entries'
      AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.id = m.record_id)
    LIMIT 1;
    IF missing_rec IS NOT NULL THEN
        RAISE EXCEPTION 'backfill mapping references missing journal_entries.%', missing_rec;
    END IF;

    SELECT r.id
    INTO conflict_rec
    FROM reading_list_items r
    JOIN tenant_backfill_mappings m
      ON m.resource_table = 'reading_list_items' AND m.record_id = r.id
    WHERE r.tenant_id IS NOT NULL AND r.tenant_id <> m.tenant_id
    LIMIT 1;
    IF conflict_rec IS NOT NULL THEN
        RAISE EXCEPTION 'backfill mapping conflicts with existing tenant_id on reading_list_items.%', conflict_rec;
    END IF;

    SELECT r.id
    INTO conflict_rec
    FROM todos r
    JOIN tenant_backfill_mappings m
      ON m.resource_table = 'todos' AND m.record_id = r.id
    WHERE r.tenant_id IS NOT NULL AND r.tenant_id <> m.tenant_id
    LIMIT 1;
    IF conflict_rec IS NOT NULL THEN
        RAISE EXCEPTION 'backfill mapping conflicts with existing tenant_id on todos.%', conflict_rec;
    END IF;

    SELECT r.id
    INTO conflict_rec
    FROM journal_entries r
    JOIN tenant_backfill_mappings m
      ON m.resource_table = 'journal_entries' AND m.record_id = r.id
    WHERE r.tenant_id IS NOT NULL AND r.tenant_id <> m.tenant_id
    LIMIT 1;
    IF conflict_rec IS NOT NULL THEN
        RAISE EXCEPTION 'backfill mapping conflicts with existing tenant_id on journal_entries.%', conflict_rec;
    END IF;

    UPDATE reading_list_items r
    SET tenant_id = m.tenant_id
    FROM tenant_backfill_mappings m
    WHERE m.resource_table = 'reading_list_items'
      AND m.record_id = r.id
      AND r.tenant_id IS NULL;

    UPDATE todos r
    SET tenant_id = m.tenant_id
    FROM tenant_backfill_mappings m
    WHERE m.resource_table = 'todos'
      AND m.record_id = r.id
      AND r.tenant_id IS NULL;

    UPDATE journal_entries r
    SET tenant_id = m.tenant_id
    FROM tenant_backfill_mappings m
    WHERE m.resource_table = 'journal_entries'
      AND m.record_id = r.id
      AND r.tenant_id IS NULL;

    SELECT count(*) INTO unmapped_count
    FROM reading_list_items
    WHERE tenant_id IS NULL OR btrim(tenant_id) = '';
    IF unmapped_count > 0 THEN
        RAISE EXCEPTION 'missing tenant_id mapping on reading_list_items (% rows)', unmapped_count;
    END IF;

    SELECT count(*) INTO unmapped_count
    FROM todos
    WHERE tenant_id IS NULL OR btrim(tenant_id) = '';
    IF unmapped_count > 0 THEN
        RAISE EXCEPTION 'missing tenant_id mapping on todos (% rows)', unmapped_count;
    END IF;

    SELECT count(*) INTO unmapped_count
    FROM journal_entries
    WHERE tenant_id IS NULL OR btrim(tenant_id) = '';
    IF unmapped_count > 0 THEN
        RAISE EXCEPTION 'missing tenant_id mapping on journal_entries (% rows)', unmapped_count;
    END IF;

    IF EXISTS (
        SELECT 1
        FROM (
            SELECT tenant_id FROM reading_list_items
            UNION
            SELECT tenant_id FROM todos
            UNION
            SELECT tenant_id FROM journal_entries
        ) r
        WHERE NOT EXISTS (
            SELECT 1
            FROM tenants t
            JOIN tenant_memberships tm ON tm.tenant_id = t.id
            JOIN users u ON u.id = tm.user_id
            WHERE t.id = r.tenant_id
              AND t.status = 'active'
              AND tm.role = 'owner'
              AND tm.status = 'active'
        )
    ) THEN
        RAISE EXCEPTION 'existing resource rows reference a tenant without an active workspace and provisioned owner';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema() AND t.relname = 'reading_list_items' AND c.conname = 'chk_reading_list_items_tenant_id'
    ) THEN
        ALTER TABLE reading_list_items
            ADD CONSTRAINT chk_reading_list_items_tenant_id CHECK (btrim(tenant_id) <> '');
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema() AND t.relname = 'todos' AND c.conname = 'chk_todos_tenant_id'
    ) THEN
        ALTER TABLE todos
            ADD CONSTRAINT chk_todos_tenant_id CHECK (btrim(tenant_id) <> '');
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema() AND t.relname = 'journal_entries' AND c.conname = 'chk_journal_entries_tenant_id'
    ) THEN
        ALTER TABLE journal_entries
            ADD CONSTRAINT chk_journal_entries_tenant_id CHECK (btrim(tenant_id) <> '');
    END IF;

    ALTER TABLE reading_list_items ALTER COLUMN tenant_id SET NOT NULL;
    ALTER TABLE todos ALTER COLUMN tenant_id SET NOT NULL;
    ALTER TABLE journal_entries ALTER COLUMN tenant_id SET NOT NULL;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema() AND t.relname = 'reading_list_items' AND c.conname = 'fk_reading_list_items_tenant'
    ) THEN
        ALTER TABLE reading_list_items
            ADD CONSTRAINT fk_reading_list_items_tenant
            FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema() AND t.relname = 'todos' AND c.conname = 'fk_todos_tenant'
    ) THEN
        ALTER TABLE todos
            ADD CONSTRAINT fk_todos_tenant
            FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE RESTRICT;
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint c
        JOIN pg_class t ON t.oid = c.conrelid
        JOIN pg_namespace n ON n.oid = t.relnamespace
        WHERE n.nspname = current_schema() AND t.relname = 'journal_entries' AND c.conname = 'fk_journal_entries_tenant'
    ) THEN
        ALTER TABLE journal_entries
            ADD CONSTRAINT fk_journal_entries_tenant
            FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE RESTRICT;
    END IF;
END $$;
-- +goose StatementEnd

CREATE INDEX IF NOT EXISTS idx_reading_list_items_tenant_id_id
    ON reading_list_items (tenant_id, id);

CREATE INDEX IF NOT EXISTS idx_todos_tenant_id_id
    ON todos (tenant_id, id);

CREATE INDEX IF NOT EXISTS idx_journal_entries_tenant_id_id
    ON journal_entries (tenant_id, id);

-- +goose Down
DROP INDEX IF EXISTS idx_journal_entries_tenant_id_id;
DROP INDEX IF EXISTS idx_todos_tenant_id_id;
DROP INDEX IF EXISTS idx_reading_list_items_tenant_id_id;

ALTER TABLE journal_entries DROP CONSTRAINT IF EXISTS fk_journal_entries_tenant;
ALTER TABLE todos DROP CONSTRAINT IF EXISTS fk_todos_tenant;
ALTER TABLE reading_list_items DROP CONSTRAINT IF EXISTS fk_reading_list_items_tenant;

ALTER TABLE journal_entries ALTER COLUMN tenant_id DROP NOT NULL;
ALTER TABLE todos ALTER COLUMN tenant_id DROP NOT NULL;
ALTER TABLE reading_list_items ALTER COLUMN tenant_id DROP NOT NULL;

ALTER TABLE journal_entries DROP CONSTRAINT IF EXISTS chk_journal_entries_tenant_id;
ALTER TABLE todos DROP CONSTRAINT IF EXISTS chk_todos_tenant_id;
ALTER TABLE reading_list_items DROP CONSTRAINT IF EXISTS chk_reading_list_items_tenant_id;
