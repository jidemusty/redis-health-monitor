package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func parseUsedMemory(report string) (int64, error) {
	for _, line := range strings.Split(report, "\n") {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, ":")
		if !ok || key != "used_memory" {
			continue
		}

		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("used_memory has invalid value %q: %w", value, err)
		}

		return n, nil
	}

	return 0, fmt.Errorf("used_memory not found in report")
}

// checkTimeout is the most time one instance's check (Redis read plus insert)
// may take before it is abandoned and the loop moves on.
const checkTimeout = 5 * time.Second

// collectOne checks a single Redis instance and stores its reading.
func collectOne(ctx context.Context, pool *pgxpool.Pool, addr string) error {
	// Give this check its own deadline, released when the check returns.
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()

	client := redis.NewClient(&redis.Options{
		Addr: addr,
	})
	defer client.Close()

	report, err := client.Info(ctx, "memory").Result()
	if err != nil {
		return err
	}

	used, err := parseUsedMemory(report)
	if err != nil {
		return err
	}

	// One timestamp, taken when we measured, used for both the row and the print.
	now := time.Now().UTC()

	_, err = pool.Exec(ctx,
		`INSERT INTO measurements (instance_name, collected_at, used_memory_bytes)
		 VALUES ($1, $2, $3)`,
		addr, now, used,
	)
	if err != nil {
		return fmt.Errorf("insert measurement: %w", err)
	}

	fmt.Printf("%s instance=%s used_memory=%d\n", now.Format(time.RFC3339), addr, used)
	return nil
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

	return collectAll(addrs, func(addr string) error {
		return collectOne(ctx, pool, addr)
	})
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
