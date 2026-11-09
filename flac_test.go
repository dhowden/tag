package tag

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestFLACBlockBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name, input, title string
		wantErr            bool
	}{
		{"comment outside block", "664c614384000000010000007801000000070000005449544c453d79", "", true},
		{"comment fits", "664c614384000014010000007801000000070000005449544c453d79", "y", false},
		{"truncated comment", "664c614384000013010000007801000000070000005449544c453d79", "", true},
		{"skip comment remainder", "664c6143040000090000000000000000ff84000014010000007801000000070000005449544c453d79", "y", false},
		{"picture outside block", "664c614386000000000000000000000000000000", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := hex.DecodeString(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			m, err := ReadFrom(bytes.NewReader(b))
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want error %v", err, tt.wantErr)
			}
			if err == nil && m.Title() != tt.title {
				t.Fatalf("title = %q, want %q", m.Title(), tt.title)
			}
		})
	}
}
