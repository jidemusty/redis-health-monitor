package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestParseHistoryQuery(t *testing.T) {
	wantFrom := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	wantTo := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		query       url.Values
		wantMetric  string
		wantErrPart string // empty means success is expected
	}{
		{
			name: "valid range",
			query: url.Values{
				"instance": {"local-redis"},
				"from":     {"2026-12-15T10:00:00Z"},
				"to":       {"2026-12-15T11:00:00Z"},
			},
			wantMetric: "used_memory_bytes",
		},
		{
			name: "valid range with a UTC offset is the same instant",
			query: url.Values{
				"instance": {"local-redis"},
				"metric":   {"connected_clients"},
				"from":     {"2026-12-15T12:00:00+02:00"},
				"to":       {"2026-12-15T13:00:00+02:00"},
			},
			wantMetric: "connected_clients",
		},
		{
			name: "empty metric",
			query: url.Values{
				"instance": {"local-redis"},
				"metric":   {""},
				"from":     {"2026-12-15T10:00:00Z"},
				"to":       {"2026-12-15T11:00:00Z"},
			},
			wantErrPart: `empty "metric"`,
		},
		{
			name: "missing instance",
			query: url.Values{
				"from": {"2026-12-15T10:00:00Z"},
				"to":   {"2026-12-15T11:00:00Z"},
			},
			wantErrPart: `"instance"`,
		},
		{
			name: "missing from",
			query: url.Values{
				"instance": {"local-redis"},
				"to":       {"2026-12-15T11:00:00Z"},
			},
			wantErrPart: `"from"`,
		},
		{
			name: "missing to",
			query: url.Values{
				"instance": {"local-redis"},
				"from":     {"2026-12-15T10:00:00Z"},
			},
			wantErrPart: `"to"`,
		},
		{
			name: "invalid from",
			query: url.Values{
				"instance": {"local-redis"},
				"from":     {"yesterday"},
				"to":       {"2026-12-15T11:00:00Z"},
			},
			wantErrPart: `invalid "from"`,
		},
		{
			name: "invalid to",
			query: url.Values{
				"instance": {"local-redis"},
				"from":     {"2026-12-15T10:00:00Z"},
				"to":       {"2026-12-15"}, // date only is not RFC 3339
			},
			wantErrPart: `invalid "to"`,
		},
		{
			name: "from equals to",
			query: url.Values{
				"instance": {"local-redis"},
				"from":     {"2026-12-15T10:00:00Z"},
				"to":       {"2026-12-15T10:00:00Z"},
			},
			wantErrPart: "must be before",
		},
		{
			name: "from after to",
			query: url.Values{
				"instance": {"local-redis"},
				"from":     {"2026-12-15T11:00:00Z"},
				"to":       {"2026-12-15T10:00:00Z"},
			},
			wantErrPart: "must be before",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instance, metric, from, to, err := parseHistoryQuery(tt.query)

			if tt.wantErrPart != "" {
				if err == nil {
					t.Fatalf("parseHistoryQuery() = (%q, %q, %s, %s), want an error containing %q",
						instance, metric, from, to, tt.wantErrPart)
				}

				if !strings.Contains(err.Error(), tt.wantErrPart) {
					t.Errorf("error = %q, want it to contain %q", err, tt.wantErrPart)
				}

				return
			}

			if err != nil {
				t.Fatalf("parseHistoryQuery() unexpected error: %v", err)
			}

			if instance != "local-redis" {
				t.Errorf("instance = %q, want %q", instance, "local-redis")
			}

			if metric != tt.wantMetric {
				t.Errorf("metric = %q, want %q", metric, tt.wantMetric)
			}

			if !from.Equal(wantFrom) {
				t.Errorf("from = %s, want %s", from, wantFrom)
			}

			if !to.Equal(wantTo) {
				t.Errorf("to = %s, want %s", to, wantTo)
			}
		})
	}
}
