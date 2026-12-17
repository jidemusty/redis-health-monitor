BEGIN;

ALTER TABLE measurements
    ADD COLUMN metric_name text NOT NULL DEFAULT 'used_memory_bytes';

ALTER TABLE measurements
    ALTER COLUMN metric_name DROP DEFAULT;

ALTER TABLE measurements
    RENAME COLUMN used_memory_bytes TO value;

CREATE INDEX measurements_instance_metric_time_idx
    ON measurements (instance_name, metric_name, collected_at);

COMMIT;