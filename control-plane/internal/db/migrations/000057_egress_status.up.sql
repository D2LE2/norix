-- Whether the node applies the internet limits of its apps (#645).
ALTER TABLE nodes
    ADD COLUMN IF NOT EXISTS egress_status TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS egress_error TEXT NOT NULL DEFAULT '';
