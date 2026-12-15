package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseRedisAddrs(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		want        []string
		wantErrPart string // empty means success is expected
	}{
		{
			name: "single address",
			raw:  "127.0.0.1:6379",
			want: []string{"127.0.0.1:6379"},
		},
		{
			name: "two addresses with whitespace around one",
			raw:  "127.0.0.1:6379,  127.0.0.1:6380 ",
			want: []string{"127.0.0.1:6379", "127.0.0.1:6380"},
		},
		{
			name: "IPv6 address in brackets",
			raw:  "[::1]:6379",
			want: []string{"[::1]:6379"},
		},
		{
			name: "hostname",
			raw:  "redis.internal:6379",
			want: []string{"redis.internal:6379"},
		},
		{
			name: "port is normalized",
			raw:  "127.0.0.1:06379",
			want: []string{"127.0.0.1:6379"},
		},
		{
			name:        "empty string",
			raw:         "",
			wantErrPart: "no addresses",
		},
		{
			name:        "whitespace only",
			raw:         " \t ",
			wantErrPart: "no addresses",
		},
		{
			name:        "empty entry in the middle",
			raw:         "127.0.0.1:6379,,127.0.0.1:6380",
			wantErrPart: "entry 2 is empty",
		},
		{
			name:        "trailing comma",
			raw:         "127.0.0.1:6379,",
			wantErrPart: "entry 2 is empty",
		},
		{
			name:        "missing port",
			raw:         "127.0.0.1",
			wantErrPart: `invalid address "127.0.0.1": missing port`,
		},
		{
			name:        "non-numeric port",
			raw:         "127.0.0.1:redis",
			wantErrPart: "port must be a number",
		},
		{
			name:        "port out of range",
			raw:         "127.0.0.1:99999",
			wantErrPart: "port must be a number",
		},
		{
			name:        "port zero",
			raw:         "127.0.0.1:0",
			wantErrPart: "port must be a number",
		},
		{
			name:        "missing host",
			raw:         ":6379",
			wantErrPart: "missing host",
		},
		{
			name:        "IPv6 without brackets",
			raw:         "::1:6379",
			wantErrPart: "invalid address",
		},
		{
			name:        "duplicate address",
			raw:         "127.0.0.1:6379,127.0.0.1:6379",
			wantErrPart: "duplicate address",
		},
		{
			name:        "duplicate after normalizing the port",
			raw:         "127.0.0.1:6379,127.0.0.1:06379",
			wantErrPart: "duplicate address",
		},
		{
			name:        "one valid and one invalid fails the whole parse",
			raw:         "127.0.0.1:6379,not-an-address",
			wantErrPart: `invalid address "not-an-address"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseRedisAddrs(tt.raw)

			if tt.wantErrPart != "" {
				if err == nil {
					t.Fatalf("parseRedisAddrs(%q) = %v, want an error containing %q", tt.raw, got, tt.wantErrPart)
				}
				if !strings.Contains(err.Error(), tt.wantErrPart) {
					t.Errorf("error = %q, want it to contain %q", err, tt.wantErrPart)
				}
				if got != nil {
					t.Errorf("got %v alongside an error, want nil", got)
				}
				return
			}

			if err != nil {
				t.Fatalf("parseRedisAddrs(%q) unexpected error: %v", tt.raw, err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("parseRedisAddrs(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}
