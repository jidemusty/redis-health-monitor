package main

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

type infoReplyHook struct {
	report string
}

func (h infoReplyHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		return next(ctx, network, addr)
	}
}

func (h infoReplyHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "info" {
			result, ok := cmd.(*redis.StringCmd)
			if !ok {
				return fmt.Errorf("INFO command has type %T, want *redis.StringCmd", cmd)
			}
			result.SetVal(h.report)
			return nil
		}
		return next(ctx, cmd)
	}
}

func (h infoReplyHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

func TestParseInfoInt(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		report  string
		want    int64
		wantErr bool
	}{
		{
			name:   "valid used_memory",
			key:    "used_memory",
			report: "# Memory\r\nused_memory:1825760\r\nused_memory_rss:9000000\r\n",
			want:   1825760,
		},
		{
			name:   "used_memory_human appears first",
			key:    "used_memory",
			report: "# Memory\r\nused_memory_human:1.74M\r\nused_memory:1825760\r\n",
			want:   1825760,
		},
		{
			name:   "zero is a valid reading",
			key:    "used_memory",
			report: "# Memory\r\nused_memory:0\r\n",
			want:   0,
		},
		{
			name:    "used_memory missing",
			key:     "used_memory",
			report:  "# Memory\r\nused_memory_human:1.74M\r\nused_memory_rss:9000000\r\n",
			wantErr: true,
		},
		{
			name:    "empty report",
			key:     "used_memory",
			report:  "",
			wantErr: true,
		},
		{
			name:    "non-numeric value",
			key:     "used_memory",
			report:  "# Memory\r\nused_memory:abc\r\n",
			wantErr: true,
		},
		{
			name:   "valid connected_clients",
			key:    "connected_clients",
			report: "# Memory\r\nconnected_clients:0\r\nonnected_clients_peak:9\r\n",
			want:   0,
		},
		{
			name:    "connected_clients missing",
			key:     "connected_clients",
			report:  "# Memory\r\nused_memory_human:1.74M\r\nonnected_clients_peak:9\r\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseInfoInt(tt.report, tt.key)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseInfoInt() = %d, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseInfoInt() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("parseInfoInt() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCheckInstance_StoresEachMetricWithSameTimestamp(t *testing.T) {
	ctx, pool := newStatusTestPool(t)
	instance := fmt.Sprintf("test-collection-%d", time.Now().UnixNano())
	cleanupStatusTestInstance(t, pool, instance)

	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	client.AddHook(infoReplyHook{report: "used_memory:1825760\r\nconnected_clients:3\r\n"})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close Redis client: %v", err)
		}
	})

	if err := checkInstance(ctx, pool, client, instance); err != nil {
		t.Fatalf("checkInstance: %v", err)
	}

	rows, err := pool.Query(ctx,
		`SELECT collected_at, metric_name, value
		 FROM measurements
		 WHERE instance_name = $1
		 ORDER BY metric_name`,
		instance,
	)
	if err != nil {
		t.Fatalf("query measurements: %v", err)
	}
	defer rows.Close()

	measurements := make(map[string]int64)
	var timestamps []time.Time
	for rows.Next() {
		var collectedAt time.Time
		var metricName string
		var value int64
		if err := rows.Scan(&collectedAt, &metricName, &value); err != nil {
			t.Fatalf("scan measurement: %v", err)
		}
		measurements[metricName] = value
		timestamps = append(timestamps, collectedAt)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read measurements: %v", err)
	}

	if got := len(measurements); got != 2 {
		t.Fatalf("stored %d metrics, want 2: %v", got, measurements)
	}
	if got := measurements[usedMemoryMetric]; got != 1825760 {
		t.Errorf("%s = %d, want 1825760", usedMemoryMetric, got)
	}
	if got := measurements[connectedClientsMetric]; got != 3 {
		t.Errorf("%s = %d, want 3", connectedClientsMetric, got)
	}
	if len(timestamps) != 2 || !timestamps[0].Equal(timestamps[1]) {
		t.Errorf("collected_at values = %v, want one shared timestamp", timestamps)
	}
}
