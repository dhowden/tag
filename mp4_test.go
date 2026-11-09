package tag

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

func TestMP4Boundaries(t *testing.T) {
	atom := func(name string, payload []byte) []byte {
		b := make([]byte, 8, 8+len(payload))
		binary.BigEndian.PutUint32(b, uint32(8+len(payload)))
		copy(b[4:], name)
		return append(b, payload...)
	}
	data := atom("data", append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte("ok")...))
	title := atom("\xa9nam", data)
	ilst := atom("ilst", title)
	custom := func(mean string) []byte {
		payload := atom("mean", append([]byte{0, 0, 0, 0}, []byte(mean)...))
		payload = append(payload, atom("name", []byte{0, 0, 0, 0, 't', 'e', 's', 't'})...)
		payload = append(payload, atom("data", []byte{0, 0, 0, 1, 'v'})...)
		return atom("----", payload)
	}
	prefix := atom("ftyp", []byte("M4A "))
	audit, err := hex.DecodeString("0000000c667479704d344120000000086d6f6f760000001aa96e616d000000126461746100000001000000006f6b")
	if err != nil {
		t.Fatal(err)
	}
	extended := append([]byte{0, 0, 0, 1, 'm', 'o', 'o', 'v', 0, 0, 0, 0, 0, 0, 0, byte(16 + len(ilst))}, ilst...)
	for _, tt := range []struct {
		name  string
		body  []byte
		title string
		err   bool
	}{
		{"audit top-level title", audit[len(prefix):], "", false},
		{"nested title", atom("moov", atom("udta", atom("meta", append([]byte{0, 0, 0, 0}, ilst...)))), "ok", false},
		{"valid following sibling", append(atom("moov", nil), atom("moov", ilst)...), "ok", false},
		{"ilst sibling is not an item", atom("moov", append(atom("ilst", nil), title...)), "", false},
		{"child over parent end", atom("moov", ilst[:len(ilst)-1]), "", true},
		{"partial child header", atom("moov", []byte{0, 0, 0}), "", true},
		{"undersized atom", []byte{0, 0, 0, 7, 'f', 'r', 'e', 'e'}, "", true},
		{"meta missing flags", atom("meta", nil), "", true},
		{"custom subatom underflow", atom("ilst", atom("----", []byte{0, 0, 0, 2, 'm', 'e', 'a', 'n'})), "", true},
		{"custom child exceeds parent", atom("ilst", atom("----", []byte{0, 0, 0, 20, 'm', 'e', 'a', 'n', 0, 0, 0, 0})), "", true},
		{"supported custom then title", atom("ilst", append(custom("com.apple.iTunes"), title...)), "ok", false},
		{"unsupported custom then title", atom("ilst", append(custom("example.invalid"), title...)), "ok", false},
		{"data child exceeds item", atom("ilst", atom("\xa9nam", data[:len(data)-1])), "", true},
		{"zero-sized top-level atom", []byte{0, 0, 0, 0, 'm', 'd', 'a', 't', 1, 2, 3}, "", false},
		{"zero-sized nested atom", atom("moov", []byte{0, 0, 0, 0, 'f', 'r', 'e', 'e'}), "", true},
		{"extended size", extended, "ok", false},
		{"extended size underflow", []byte{0, 0, 0, 1, 'f', 'r', 'e', 'e', 0, 0, 0, 0, 0, 0, 0, 8}, "", true},
		{"extended size overflow", []byte{0, 0, 0, 1, 'f', 'r', 'e', 'e', 255, 255, 255, 255, 255, 255, 255, 255}, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, err := ReadFrom(bytes.NewReader(append(append([]byte(nil), prefix...), tt.body...)))
			if (err != nil) != tt.err {
				t.Fatalf("error = %v, want error %v", err, tt.err)
			}
			if err == nil && m.Title() != tt.title {
				t.Fatalf("title = %q, want %q", m.Title(), tt.title)
			}
			if tt.name == "supported custom then title" && m.Raw()["test"] != "v" {
				t.Fatalf("custom value = %v, want v", m.Raw()["test"])
			}
		})
	}
}
