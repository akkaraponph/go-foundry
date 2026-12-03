-- Enable PostgreSQL Row-Level Security on tenant resource tables.
-- Runtime connections must run as a non-owner role without BYPASSRLS and bind
-- app.tenant_id transaction-locally via set_config('app.tenant_id', id, true).

-- +goose Up
ALTER TABLE reading_list_items ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS reading_list_items_tenant_isolation ON reading_list_items;
CREATE POLICY reading_list_items_tenant_isolation ON reading_list_items
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

ALTER TABLE todos ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS todos_tenant_isolation ON todos;
CREATE POLICY todos_tenant_isolation ON todos
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

ALTER TABLE journal_entries ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS journal_entries_tenant_isolation ON journal_entries;
CREATE POLICY journal_entries_tenant_isolation ON journal_entries
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

-- +goose Down
DROP POLICY IF EXISTS journal_entries_tenant_isolation ON journal_entries;
ALTER TABLE journal_entries DISABLE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS todos_tenant_isolation ON todos;
ALTER TABLE todos DISABLE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS reading_list_items_tenant_isolation ON reading_list_items;
ALTER TABLE reading_list_items DISABLE ROW LEVEL SECURITY;
