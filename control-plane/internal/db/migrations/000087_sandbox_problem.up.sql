-- What the sandboxes of a node do not have, and why (#789).
ALTER TABLE nodes ADD COLUMN sandbox_problem TEXT NOT NULL DEFAULT '';
