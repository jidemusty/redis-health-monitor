package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Measurement struct {
	InstanceName string    `json:"instanceName"`
	CollectedAt  time.Time `json:"collectedAt"`
	MetricName   string    `json:"metricName"`
	Value        int64     `json:"value"`
}

// queryMeasurements returns the readings for one instance and metric with
// from <= collected_at < to, oldest first.
func queryMeasurements(ctx context.Context, pool *pgxpool.Pool, instanceName, metricName string, from, to time.Time) ([]Measurement, error) {
	rows, err := pool.Query(ctx,
		`SELECT instance_name, collected_at, metric_name, value
		 FROM measurements
		 WHERE instance_name = $1
		   AND metric_name = $2
		   AND collected_at >= $3
		   AND collected_at < $4
		 ORDER BY collected_at`,
		instanceName, metricName, from, to,
	)
	if err != nil {
		return nil, fmt.Errorf("query measurements: %w", err)
	}
	defer rows.Close()

	measurements := []Measurement{}
	for rows.Next() {
		var m Measurement
		if err := rows.Scan(&m.InstanceName, &m.CollectedAt, &m.MetricName, &m.Value); err != nil {
			return nil, fmt.Errorf("scan measurement: %w", err)
		}
		m.CollectedAt = m.CollectedAt.UTC()
		measurements = append(measurements, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read measurements: %w", err)
	}

	return measurements, nil
}
