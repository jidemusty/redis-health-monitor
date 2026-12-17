package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	usedMemoryMetric       = "used_memory_bytes"
	connectedClientsMetric = "connected_clients"
	evictedKeysMetric      = "evicted_keys"
	keyspaceHitsMetric     = "keyspace_hits"
	keyspaceMissesMetric   = "keyspace_misses"
)

type redisMetrics struct {
	UsedMemory       int64
	ConnectedClients int64
	EvictedKeys      int64
	KeyspaceHits     int64
	KeyspaceMisses   int64
}

func newRedisClients(addrs []string) map[string]*redis.Client {
	clients := make(map[string]*redis.Client, len(addrs))

	for _, addr := range addrs {
		clients[addr] = redis.NewClient(&redis.Options{
			Addr:                  addr,
			PoolSize:              1,
			MaxActiveConns:        1,
			ContextTimeoutEnabled: true,
		})
	}

	return clients
}

func closeRedisClients(clients map[string]*redis.Client) {
	for addr, c := range clients {
		if err := c.Close(); err != nil {
			log.Printf("close redis %s: %v", addr, err)
		}
	}
}

func parseInfoInt(report, key string) (int64, error) {
	for _, line := range strings.Split(report, "\n") {
		line = strings.TrimSpace(line)
		k, value, ok := strings.Cut(line, ":")
		if !ok || k != key {
			continue
		}

		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q has invalid value %q: %w", key, value, err)
		}

		return n, nil
	}

	return 0, fmt.Errorf("%q not found in report", key)
}

func collectRedisMetrics(ctx context.Context, client *redis.Client) (redisMetrics, error) {
	report, err := client.Info(ctx).Result()
	if err != nil {
		return redisMetrics{}, err
	}

	var metrics redisMetrics

	fields := []struct {
		key    string
		target *int64
	}{
		{"used_memory", &metrics.UsedMemory},
		{"connected_clients", &metrics.ConnectedClients},
		{"evicted_keys", &metrics.EvictedKeys},
		{"keyspace_hits", &metrics.KeyspaceHits},
		{"keyspace_misses", &metrics.KeyspaceMisses},
	}

	for _, field := range fields {
		value, err := parseInfoInt(report, field.key)
		if err != nil {
			return redisMetrics{}, err
		}

		*field.target = value
	}

	return metrics, nil
}

const (
	// checkTimeout is the most time one instance's check (Redis read plus
	// measurement insert) may take before it is abandoned and the loop moves on.
	checkTimeout = 5 * time.Second

	// statusTimeout bounds the instance_status write that follows every check.
	statusTimeout = 2 * time.Second
)

// checkInstance reads metrics from one Redis instance and stores them together.
// The Redis read and the insert share one check context with its
// own deadline, derived from ctx, so a slow instance is abandoned after
// checkTimeout without canceling ctx itself.
func checkInstance(ctx context.Context, pool *pgxpool.Pool, client *redis.Client, addr string) error {
	checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	metrics, err := collectRedisMetrics(checkCtx, client)
	if err != nil {
		return err
	}

	// Taken when we measured, used for both the row and the print.
	measuredAt := time.Now().UTC()

	_, err = pool.Exec(checkCtx,
		`INSERT INTO measurements (instance_name, collected_at, metric_name, value)
		 VALUES ($1, $2, $3, $4),
		        ($1, $2, $5, $6),
		        ($1, $2, $7, $8),
		        ($1, $2, $9, $10),
		        ($1, $2, $11, $12)`,
		addr, measuredAt,
		usedMemoryMetric, metrics.UsedMemory,
		connectedClientsMetric, metrics.ConnectedClients,
		evictedKeysMetric, metrics.EvictedKeys,
		keyspaceHitsMetric, metrics.KeyspaceHits,
		keyspaceMissesMetric, metrics.KeyspaceMisses,
	)
	if err != nil {
		return fmt.Errorf("insert measurement: %w", err)
	}

	fmt.Printf(
		"%s instance=%s used_memory=%d connected_clients=%d evicted_keys=%d keyspace_hits=%d keyspace_misses=%d\n",
		measuredAt.Format(time.RFC3339),
		addr,
		metrics.UsedMemory,
		metrics.ConnectedClients,
		metrics.EvictedKeys,
		metrics.KeyspaceHits,
		metrics.KeyspaceMisses,
	)

	return nil
}

// collectOne checks one Redis instance, then records the outcome, success or
// failure, in instance_status. ctx is the parent (service) context.
//
// The check and the status write get separate contexts derived from ctx. A
// check that times out cancels only its own context, so the status write can
// still record the failure. If ctx itself is canceled (shutdown), both are
// canceled, which is preferable to doing database work after shutdown.
//
// It returns the collection error and the status-write error joined, so
// neither hides the other. Both are nil if everything worked.
func collectOne(ctx context.Context, pool *pgxpool.Pool, client *redis.Client, addr string) error {
	attemptedAt := time.Now().UTC()

	collectErr := checkInstance(ctx, pool, client, addr)

	statusCtx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()

	statusErr := recordInstanceStatus(statusCtx, pool, addr, attemptedAt, collectErr)

	return errors.Join(collectErr, statusErr)
}

func collectRound(ctx context.Context, pool *pgxpool.Pool, clients map[string]*redis.Client, addrs []string) error {
	return collectAll(addrs, func(addr string) error {
		return collectOne(ctx, pool, clients[addr], addr)
	})
}

func run() error {
	// Check configuration first, before doing any work.
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set")
	}

	addrs, err := redisAddrsFromEnv()
	if err != nil {
		return err
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("open postgres pool: %w", err)
	}
	defer pool.Close()

	clients := newRedisClients(addrs)
	defer closeRedisClients(clients)

	return collectRound(ctx, pool, clients, addrs)
}

func main() {
	var err error

	switch {
	case len(os.Args) == 1:
		err = run()
	case len(os.Args) == 2 && os.Args[1] == "serve":
		err = serve()
	default:
		err = fmt.Errorf("unknown arguments %q: expected no arguments (collect) or \"serve\"",
			strings.Join(os.Args[1:], " "))
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
