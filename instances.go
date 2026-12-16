package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// freshWindow is how recent an instance's last success must be to count as fresh.
const freshWindow = 45 * time.Second

// Freshness value
const (
	freshnessFresh       = "fresh"
	freshnessStale       = "stale"
	freshnessUnavailable = "unavailable"
)

// instanceFreshness classifies how recent an instance's last successful check is.
//
//   - no success yet (nil)                 -> "unavailable"
//   - success at most freshWindow ago      -> "fresh" (exactly freshWindow counts)
//   - success more than freshWindow ago    -> "stale"
//
// It looks only at lastSuccessAt. Whether the latest attempt failed
// (last_error) is separate information and is deliberately not an input. A
// success time in the future, from clock skew, counts as fresh. now is a
// parameter so callers and tests control the clock.
func instanceFreshness(lastSuccessAt *time.Time, now time.Time) string {
	if lastSuccessAt == nil {
		return freshnessUnavailable
	}

	if now.Sub(*lastSuccessAt) <= freshWindow {
		return freshnessFresh
	}

	return freshnessStale
}

// redisAddrsFromEnv returns the configured Redis addresses from REDIS_ADDRS.
// It returns an error if the variable is unset or contains an invalid address.
func redisAddrsFromEnv() ([]string, error) {
	addrs, err := parseRedisAddrs(os.Getenv("REDIS_ADDRS"))
	if err != nil {
		return nil, fmt.Errorf("REDIS_ADDRS: %w", err)
	}

	return addrs, nil
}

// instancesHandler serves GET /api/instances. It lists the configured Redis
// addresses and nothing else: it does not contact Redis or PostgreSQL, so the
// list is configuration, not proof that the instance is reachable.
func instancesHandler(pool *pgxpool.Pool, addrs []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// r.Context() is canceled if the client disconnects, which also cancels the query.
		statuses, err := queryInstanceStatuses(r.Context(), pool, addrs, time.Now().UTC())
		if err != nil {
			log.Printf("instances: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}

		// Only now that the query worked do we commit to a JSON response.
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(statuses); err != nil {
			// The status line is already sent, so all we can do is log.
			log.Printf("encode instances: %v", err)
		}
	}
}

// InstanceStatus is the status of one configured instance, as returned to API
// clients. The nullable fields are JSON null when there is nothing to report,
// for example before the first attempt.
type InstanceStatus struct {
	InstanceName  string     `json:"instanceName"`
	LastAttemptAt *time.Time `json:"lastAttemptAt"`
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
	LastError     *string    `json:"lastError"`
	Freshness     string     `json:"freshness"`
}

// queryInstanceStatuses returns one InstanceStatus per configured address, in
// the order of addrs. It reads all known rows with a single query, so the
// number of database round trips does not grow with the number of instances.
// An address with no row is still listed, with null status fields and
// freshness "unavailable". now is used to compute freshness.
func queryInstanceStatuses(ctx context.Context, pool *pgxpool.Pool, addrs []string, now time.Time) ([]InstanceStatus, error) {
	if len(addrs) == 0 {
		return []InstanceStatus{}, nil
	}

	// ANY($1::text[]) matches every name in the array, and only those names:
	// rows for instances that are not configured are never read.
	rows, err := pool.Query(ctx,
		`SELECT instance_name, last_attempt_at, last_success_at, last_error
		 FROM instance_status
		 WHERE instance_name = ANY($1::text[])`,
		addrs,
	)
	if err != nil {
		return nil, fmt.Errorf("query instance status: %w", err)
	}
	defer rows.Close()

	found := make(map[string]InstanceStatus, len(addrs))

	for rows.Next() {
		var (
			name        string
			lastAttempt time.Time
			lastSuccess *time.Time
			lastError   *string
		)

		if err := rows.Scan(&name, &lastAttempt, &lastSuccess, &lastError); err != nil {
			return nil, fmt.Errorf("scan instance status: %w", err)
		}

		lastAttempt = lastAttempt.UTC()

		if lastSuccess != nil {
			utc := lastSuccess.UTC()
			lastSuccess = &utc
		}

		found[name] = InstanceStatus{
			InstanceName:  name,
			LastAttemptAt: &lastAttempt,
			LastSuccessAt: lastSuccess,
			LastError:     lastError,
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read instance status: %w", err)
	}

	return assembleStatuses(addrs, found, now), nil
}

// assembleStatuses builds the response by walking addrs in order, so the
// output order follows the configuration, not the order the database returned
// rows in. It needs no database, which keeps it easy to test.
func assembleStatuses(addrs []string, found map[string]InstanceStatus, now time.Time) []InstanceStatus {
	statuses := make([]InstanceStatus, 0, len(addrs)) // non-nil, so JSON gets [] and not null
	for _, addr := range addrs {
		s, ok := found[addr]
		if !ok {
			// Configured but never attempted: no row yet.
			s = InstanceStatus{InstanceName: addr}
		}
		s.Freshness = instanceFreshness(s.LastSuccessAt, now)
		statuses = append(statuses, s)
	}
	return statuses
}
