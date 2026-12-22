# redis-health-monitor

A Go service that checks Redis every 15 seconds and stores measurements in
PostgreSQL. The [Grafana data source plugin](https://github.com/jidemusty/redis-health-grafana-datasource)
queries that history and shows when each instance last reported data.

The monitor reads Redis with `INFO` and checks at most two instances at once.
If one check fails, the monitor records the error and keeps the previous
readings. A last success older than 45 seconds is stale. An instance that has
never reported data is unavailable.

## Run locally

You need Docker Compose, Go 1.27.4, Node.js 24, and pnpm. Clone both repos into
the same parent folder. Compose mounts the plugin from the sibling repo's `dist/`
directory.

```sh
git clone https://github.com/jidemusty/redis-health-monitor.git
git clone https://github.com/jidemusty/redis-health-grafana-datasource.git
cd redis-health-grafana-datasource
pnpm install --frozen-lockfile
pnpm run build
cp plugin.json dist/
cp -R img dist/
env GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o dist/redis_health_plugin_linux_arm64 ./pkg
cd ../redis-health-monitor
```

The build command targets ARM64 Grafana (for example, on Apple Silicon). For an
x86-64 Grafana container, use `GOARCH=amd64` and end the filename with `_linux_amd64`.

Create `.env` in the monitor repo with a local password made of letters and
numbers:

```text
POSTGRES_PASSWORD=choose-a-local-password
```

Start PostgreSQL and the three Redis instances:

```sh
docker compose up -d db redis1 redis2 redis3
docker compose exec db pg_isready -h 127.0.0.1
```

Once PostgreSQL is accepting connections, create the tables and start the rest
of the stack:

```sh
docker compose exec -T db psql -U monitor -d redis_health -v ON_ERROR_STOP=1 < schema.sql
docker compose up -d
```

Open [Grafana](http://localhost:3000) and sign in (`admin` / `admin` on a fresh
install). Add the **Redis Health** data source, set its URL to `http://monitor:8080`,
and click **Save & test**. In Explore, select `redis1:6379` and **Used memory (bytes)**.
If the database is new, give the collector a few seconds to write the first reading.

## Start again later

To keep the containers, Grafana settings, and history, stop and restart the stack:

```sh
docker compose stop
docker compose start
```

If you ran `docker compose down`, the PostgreSQL volume and history remain. Run
`docker compose up -d`; you may need to add the data source in Grafana again,
because this Compose setup does not persist Grafana's settings.

If you ran `docker compose down -v`, the PostgreSQL volume and history are gone.
Recreate the database tables before starting the full stack:

```sh
docker compose up -d db redis1 redis2 redis3
docker compose exec db pg_isready -h 127.0.0.1
docker compose exec -T db psql -U monitor -d redis_health -v ON_ERROR_STOP=1 < schema.sql
docker compose up -d
```

Wait for `pg_isready` to report that PostgreSQL is accepting connections before
running the schema command. The `.env` file and plugin `dist/` directory remain;
rebuild the plugin only if its code changed.

## Try an outage

Stop one Redis instance:

```sh
docker compose stop redis1
```

Wait about a minute, then refresh Explore. `redis1:6379` should show stale
freshness and a collection error. `redis2:6379` should stay fresh.

Start Redis again:

```sh
docker compose start redis1
```

After one or two collection cycles, `redis1:6379` should return to fresh. Its
older measurements remain in history.

## API

- `GET /api/instances` lists each instance's freshness, last attempt, last success,
  and latest collection error, if any.
- `GET /api/measurements` takes `instance`, `from`, `to`, and an optional `metric`
  (default `used_memory_bytes`). Use RFC 3339 timestamps. Results are oldest first,
  include `from`, exclude `to`, and return `[]` if nothing matches.

Each reading has `instanceName`, `collectedAt`, `metricName`, and `value`.
Alongside memory in bytes, the monitor records `connected_clients`, `evicted_keys`,
`keyspace_hits`, and `keyspace_misses`. The last three are counters and can reset
when Redis restarts.

If you're upgrading a database with the old `used_memory_bytes` column, stop the
monitor and apply [migration 001](migrations/001_measurements_narrow.sql) once
before restarting it. The migration keeps the existing readings.

## Load test

The test queries `/api/measurements` for one hour of `used_memory_bytes` history
for `redis1:6379`. Run it once the monitor has collected data:

```sh
docker compose exec -T monitor go run ./cmd/loadtest
```

On Dec 21, 2026, five runs on local Docker Compose on a Mac used 100 requests
each with five workers. All 500 requests succeeded. Ranges across the five runs:

| Metric | Observed range |
| --- | --- |
| Attempts per second | 3,320 to 5,128 |
| p50 latency | 0.56 to 0.90 ms |
| p95 latency | 2.94 to 4.46 ms |
| p99 latency | 3.12 to 6.46 ms |

Each run lasted about 20 to 30 ms. The client ran inside the monitor container
and queried the same time range throughout each run. These numbers describe a
local burst, not sustained throughput or production capacity. The test only
exercises the history API, not Grafana or collection under sustained load.
