CREATE TABLE IF NOT EXISTS measurements (
    instance_name     text        NOT NULL,
    collected_at      timestamptz NOT NULL,
    used_memory_bytes bigint      NOT NULL CHECK (used_memory_bytes >= 0)
);

CREATE TABLE IF NOT EXISTS instance_status (
    instance_name   text        PRIMARY KEY,
    last_attempt_at timestamptz NOT NULL,
    last_success_at timestamptz,
    last_error      text
);