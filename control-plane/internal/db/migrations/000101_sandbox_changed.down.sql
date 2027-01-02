CREATE OR REPLACE FUNCTION sandbox_state_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' OR NEW.state <> OLD.state THEN
        INSERT INTO sandbox_events (organization_id, sandbox_id, kind, detail) VALUES (NEW.organization_id, NEW.id, NEW.state, NEW.state_message);
    END IF;
    RETURN NEW;
END $$;
DELETE FROM notification_outbox WHERE event_kind = 'sandbox.changed';
UPDATE notification_channels SET events = events - 'sandbox.changed' WHERE events ? 'sandbox.changed';
