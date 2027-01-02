-- A destination of the notifications can hear about each change of a sandbox (#443), in the same transaction. Nobody
-- does until they choose it. The ones that wait for somebody in a pool, or that prepare a template, say nothing.
CREATE OR REPLACE FUNCTION sandbox_state_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE event BIGINT;
BEGIN
    IF TG_OP = 'INSERT' OR NEW.state <> OLD.state THEN
        INSERT INTO sandbox_events (organization_id, sandbox_id, kind, detail) VALUES (NEW.organization_id, NEW.id, NEW.state, NEW.state_message)
            RETURNING id INTO event;
        IF NEW.prepared_for IS NULL THEN
            INSERT INTO notification_outbox (organization_id, project_id, channel_id, event_kind, dedupe_key, payload)
            SELECT c.organization_id, c.project_id, c.id, 'sandbox.changed', 'sandbox.changed:' || event, jsonb_build_object(
                'event', 'sandbox.changed', 'event_id', event::text, 'project_id', NEW.project_id::text,
                'project_name', COALESCE((SELECT p.name FROM projects p WHERE p.id = NEW.project_id), ''),
                'sandbox_id', NEW.id::text, 'sandbox_name', NEW.name, 'state', NEW.state, 'message', NEW.state_message,
                'at', to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
            FROM notification_channels c
            WHERE c.organization_id = NEW.organization_id AND c.enabled AND c.events ? 'sandbox.changed' AND (c.project_id IS NULL OR c.project_id = NEW.project_id)
            ON CONFLICT (channel_id, dedupe_key) DO NOTHING;
        END IF;
    END IF;
    RETURN NEW;
END $$;
