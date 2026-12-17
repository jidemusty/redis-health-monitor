package main

import "testing"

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
