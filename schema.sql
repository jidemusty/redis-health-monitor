CREATE TABLE IF NOT EXISTS measurements (
    instance_name text        NOT NULL,
    collected_at  timestamptz NOT NULL,
    metric_name   text        NOT NULL,
    value         bigint      NOT NULL CHECK (value >= 0)
);

CREATE INDEX IF NOT EXISTS measurements_instance_metric_time_idx
    ON measurements (instance_name, metric_name, collected_at);

CREATE TABLE IF NOT EXISTS instance_status (
    instance_name   text        PRIMARY KEY,
    last_attempt_at timestamptz NOT NULL,
    last_success_at timestamptz,
    last_error      text
);