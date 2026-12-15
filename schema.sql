CREATE TABLE IF NOT EXISTS measurements (
    instance_name     text        NOT NULL,
    collected_at      timestamptz NOT NULL,
    used_memory_bytes bigint      NOT NULL CHECK (used_memory_bytes >= 0)
);