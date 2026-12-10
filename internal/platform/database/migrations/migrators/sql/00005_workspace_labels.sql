-- +goose Up
ALTER TABLE labels
    ADD CONSTRAINT chk_labels_id CHECK (btrim(id) <> ''),
    ADD CONSTRAINT chk_labels_name CHECK (
        char_length(name) BETWEEN 1 AND 50
        AND name = btrim(name, U&'\0009\000a\000b\000c\000d\0020\0085\00a0\1680\2000\2001\2002\2003\2004\2005\2006\2007\2008\2009\200a\2028\2029\202f\205f\3000')
    ),
    ADD CONSTRAINT fk_labels_tenant FOREIGN KEY (tenant_id) REFERENCES tenants(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_labels_tenant_id UNIQUE (tenant_id, id);

CREATE UNIQUE INDEX uq_labels_tenant_name
    ON labels (tenant_id, casefold(name COLLATE pg_catalog.pg_unicode_fast));

-- Replace the existing lookup index with a unique index for the composite FK.
DROP INDEX idx_todos_tenant_id_id;
CREATE UNIQUE INDEX idx_todos_tenant_id_id ON todos (tenant_id, id);

ALTER TABLE todo_labels
    ADD CONSTRAINT fk_todo_labels_todo FOREIGN KEY (tenant_id, todo_id)
        REFERENCES todos(tenant_id, id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_todo_labels_label FOREIGN KEY (tenant_id, label_id)
        REFERENCES labels(tenant_id, id) ON DELETE CASCADE;

ALTER TABLE labels ENABLE ROW LEVEL SECURITY;
CREATE POLICY labels_tenant_isolation ON labels
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

ALTER TABLE todo_labels ENABLE ROW LEVEL SECURITY;
CREATE POLICY todo_labels_tenant_isolation ON todo_labels
    FOR ALL
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

-- +goose Down
DROP POLICY todo_labels_tenant_isolation ON todo_labels;
ALTER TABLE todo_labels DISABLE ROW LEVEL SECURITY;

DROP POLICY labels_tenant_isolation ON labels;
ALTER TABLE labels DISABLE ROW LEVEL SECURITY;

ALTER TABLE todo_labels
    DROP CONSTRAINT fk_todo_labels_label,
    DROP CONSTRAINT fk_todo_labels_todo;

DROP INDEX idx_todos_tenant_id_id;
CREATE INDEX idx_todos_tenant_id_id ON todos (tenant_id, id);

DROP INDEX uq_labels_tenant_name;
ALTER TABLE labels
    DROP CONSTRAINT uq_labels_tenant_id,
    DROP CONSTRAINT fk_labels_tenant,
    DROP CONSTRAINT chk_labels_name,
    DROP CONSTRAINT chk_labels_id;
