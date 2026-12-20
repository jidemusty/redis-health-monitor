package main

import "testing"

func TestListenAddrFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "empty uses loopback", want: "127.0.0.1:8080"},
		{name: "configured address overrides default", value: "0.0.0.0:8080", want: "0.0.0.0:8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LISTEN_ADDR", tt.value)
			if got := listenAddrFromEnv(); got != tt.want {
				t.Errorf("listenAddrFromEnv() with LISTEN_ADDR=%q = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}
