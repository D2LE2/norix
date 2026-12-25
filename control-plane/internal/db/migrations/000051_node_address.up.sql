-- The IP that the panel sees when the node connects, to open its applications (#571).
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS address TEXT NOT NULL DEFAULT '';
