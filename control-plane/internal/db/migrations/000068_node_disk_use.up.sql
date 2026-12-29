-- What fills the disk of each node (#732). NULL: its agent has not measured it.
ALTER TABLE nodes
    ADD COLUMN disk_data_mb BIGINT,
    ADD COLUMN disk_images_mb BIGINT,
    ADD COLUMN disk_removable_mb BIGINT;
