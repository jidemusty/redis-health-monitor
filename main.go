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

func run() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set")
	}

	addr, err := redisAddrFromEnv()
	if err != nil {
		return err
	}

	ctx := context.Background()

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

	now := time.Now().UTC()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("open postgres pool: %w", err)
	}
	defer pool.Close()

	_, err = pool.Exec(ctx,
		`INSERT INTO measurements (instance_name, collected_at, used_memory_bytes)
		 VALUES ($1, $2, $3)`,
		addr, now, used,
	)
	if err != nil {
		return fmt.Errorf("insert measurement: %w", err)
	}

	fmt.Printf("%s used_memory=%d\n", now.Format(time.RFC3339), used)
	return nil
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
