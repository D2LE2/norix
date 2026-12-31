DELETE FROM sandboxes WHERE prepared_for IS NOT NULL;
ALTER TABLE sandboxes DROP COLUMN prepared_for;
DROP TABLE sandbox_pools;
DROP TABLE sandbox_templates;
DELETE FROM sandbox_snapshots WHERE for_template;
ALTER TABLE sandbox_snapshots DROP COLUMN for_template;
