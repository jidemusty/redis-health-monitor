package main

import "testing"

func TestParseUsedMemory(t *testing.T) {
	tests := []struct {
		name    string
		report  string
		want    int64
		wantErr bool
	}{
		{
			name:   "valid used_memory",
			report: "# Memory\r\nused_memory:1825760\r\nused_memory_rss:9000000\r\n",
			want:   1825760,
		},
		{
			name:   "used_memory_human appears first",
			report: "# Memory\r\nused_memory_human:1.74M\r\nused_memory:1825760\r\n",
			want:   1825760,
		},
		{
			name:   "zero is a valid reading",
			report: "# Memory\r\nused_memory:0\r\n",
			want:   0,
		},
		{
			name:    "used_memory missing",
			report:  "# Memory\r\nused_memory_human:1.74M\r\nused_memory_rss:9000000\r\n",
			wantErr: true,
		},
		{
			name:    "empty report",
			report:  "",
			wantErr: true,
		},
		{
			name:    "non-numeric value",
			report:  "# Memory\r\nused_memory:abc\r\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseUsedMemory(tt.report)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseUsedMemory() = %d, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseUsedMemory() unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("parseUsedMemory() = %d, want %d", got, tt.want)
			}
		})
	}
}
