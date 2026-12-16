package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func recordInstanceStatus(ctx context.Context, pool *pgxpool.Pool, instance string, attemptedAt time.Time, collectErr error) error {
	var lastSuccessAt *time.Time
	var lastError *string

	if collectErr == nil {
		lastSuccessAt = &attemptedAt
	} else {
		msg := collectErr.Error()
		lastError = &msg
	}

	_, err := pool.Exec(ctx,
		`INSERT INTO instance_status (instance_name, last_attempt_at, last_success_at, last_error)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT (instance_name) DO UPDATE SET
		     last_attempt_at = EXCLUDED.last_attempt_at,
		     last_success_at = COALESCE(EXCLUDED.last_success_at, instance_status.last_success_at),
		     last_error      = EXCLUDED.last_error`,
		instance, attemptedAt, lastSuccessAt, lastError,
	)

	if err != nil {
		return fmt.Errorf("record status for %s: %w", instance, err)
	}

	return nil
}
