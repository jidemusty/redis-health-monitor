package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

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
	client := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:6379",
	})

	defer client.Close()

	report, err := client.Info(context.Background(), "memory").Result()
	if err != nil {
		return err
	}

	used, err := parseUsedMemory(report)
	if err != nil {
		return err
	}

	fmt.Printf("%s used_memory=%d\n", time.Now().UTC().Format(time.RFC3339), used)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
