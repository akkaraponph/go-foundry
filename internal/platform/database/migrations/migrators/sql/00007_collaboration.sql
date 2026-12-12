-- +goose Up
ALTER TABLE invitations
    ADD CONSTRAINT invitation_workspace FOREIGN KEY (tenant_id) REFERENCES tenants(id),
    ADD CONSTRAINT invitation_target FOREIGN KEY (invited_user_id) REFERENCES users(id),
    ADD CONSTRAINT invitation_sender FOREIGN KEY (inviter_id) REFERENCES users(id),
    ADD CONSTRAINT invitation_valid CHECK (role IN ('member','admin') AND invited_user_id <> inviter_id
        AND status IN ('pending','expired','revoked','accepted','declined')
        AND expires_at = created_at + interval '168 hours');
CREATE UNIQUE INDEX invitation_pending ON invitations (tenant_id, invited_user_id) WHERE status = 'pending';

ALTER TABLE notifications
    ADD CONSTRAINT notification_workspace FOREIGN KEY (tenant_id) REFERENCES tenants(id),
    ADD CONSTRAINT notification_user FOREIGN KEY (recipient_id) REFERENCES users(id),
    ADD CONSTRAINT notification_once UNIQUE (recipient_id, type, event_id);

ALTER TABLE todos ADD CONSTRAINT recurrence_valid CHECK (
    (frequency IS NULL AND recurrence_interval IS NULL AND ends_on IS NULL)
    OR (due_at IS NOT NULL AND frequency IS NOT NULL AND frequency IN ('daily','weekly','monthly')
        AND recurrence_interval IS NOT NULL AND recurrence_interval BETWEEN 1 AND 365
        AND (ends_on IS NULL OR (ends_on ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'
            AND ends_on::date >= (due_at AT TIME ZONE 'UTC')::date))));

ALTER TABLE todo_activities
    ADD CONSTRAINT activity_todo FOREIGN KEY (tenant_id,todo_id) REFERENCES todos(tenant_id,id) ON DELETE CASCADE,
    ADD CONSTRAINT activity_actor FOREIGN KEY (actor_id) REFERENCES users(id);
-- Retain this marker even if the generated child is deleted.
CREATE UNIQUE INDEX occurrence_once ON todo_activities (tenant_id,todo_id) WHERE next_id IS NOT NULL;

ALTER TABLE todo_views
    ADD CONSTRAINT view_workspace FOREIGN KEY (tenant_id) REFERENCES tenants(id),
    ADD CONSTRAINT view_creator FOREIGN KEY (creator_id) REFERENCES users(id),
    ADD CONSTRAINT view_valid CHECK (char_length(btrim(name)) BETWEEN 1 AND 100 AND jsonb_typeof(filters) = 'object');
ALTER TABLE todo_views ENABLE ROW LEVEL SECURITY;
CREATE POLICY todo_views_tenant_isolation ON todo_views
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));
ALTER TABLE todo_activities ENABLE ROW LEVEL SECURITY;
CREATE POLICY todo_activities_tenant_isolation ON todo_activities
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), ''));

-- +goose Down
DROP POLICY todo_views_tenant_isolation ON todo_views;
ALTER TABLE todo_views DISABLE ROW LEVEL SECURITY;
DROP POLICY todo_activities_tenant_isolation ON todo_activities;
ALTER TABLE todo_activities DISABLE ROW LEVEL SECURITY;
ALTER TABLE todo_views DROP CONSTRAINT view_valid, DROP CONSTRAINT view_creator, DROP CONSTRAINT view_workspace;
DROP INDEX occurrence_once;
ALTER TABLE todo_activities DROP CONSTRAINT activity_actor, DROP CONSTRAINT activity_todo;
ALTER TABLE todos DROP CONSTRAINT recurrence_valid;
ALTER TABLE notifications DROP CONSTRAINT notification_once, DROP CONSTRAINT notification_user, DROP CONSTRAINT notification_workspace;
DROP INDEX invitation_pending;
ALTER TABLE invitations DROP CONSTRAINT invitation_valid, DROP CONSTRAINT invitation_sender, DROP CONSTRAINT invitation_target, DROP CONSTRAINT invitation_workspace;
