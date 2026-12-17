package server

import "testing"

func TestParseAuditRetentionDays(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"30", 30, false},
		{" 7 ", 7, false},
		{"36500", 36500, false},
		{"36501", 0, true},
		{"-1", 0, true},
		{"abc", 0, true},
	} {
		got, err := parseAuditRetentionDays(tc.raw)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Fatalf("parseAuditRetentionDays(%q) = %d, %v; want %d, err=%v", tc.raw, got, err, tc.want, tc.wantErr)
		}
	}
}
