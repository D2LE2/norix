-- Intentionally empty: revoking app grants would break a running control plane.
-- Roll forward only; restore ACLs via 000042.up.sql if needed.
SELECT 1;
