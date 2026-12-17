# redis-health-monitor

## Measurement history

`GET /api/measurements?instance=127.0.0.1:6380&metric=used_memory_bytes&from=2026-12-17T00:00:00Z&to=2026-12-17T01:00:00Z`
returns readings oldest first for one instance and metric. `from` is included and
`to` is excluded. Omit `metric` to query `used_memory_bytes`. If no readings
match, the API returns `[]`.

The service also collects `connected_clients` and three cumulative counters:
`evicted_keys`, `keyspace_hits`, and `keyspace_misses`. Counters can reset when
Redis restarts.

Each reading has `instanceName`, `collectedAt`, `metricName`, and `value`.
For memory readings, `value` is in bytes and replaces the old `usedMemoryBytes` field.

For a fresh database, use [schema.sql](schema.sql). For an existing database with
the old `used_memory_bytes` column, stop the service, apply
[migration 001](migrations/001_measurements_narrow.sql) once, then start the updated
service. The migration preserves existing memory readings.
