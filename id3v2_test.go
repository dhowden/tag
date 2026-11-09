// Copyright 2015, David Howden
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tag

import (
	"bytes"
	"encoding/hex"
	"reflect"
	"testing"
)

func TestUnsynchroniser(t *testing.T) {
	tests := []struct {
		input  []byte
		output []byte
	}{
		{
			input:  []byte{},
			output: []byte{},
		},

		{
			input:  []byte{0x00},
			output: []byte{0x00},
		},

		{
			input:  []byte{0xFF},
			output: []byte{0xFF},
		},

		{
			input:  []byte{0xFF, 0x00},
			output: []byte{0xFF},
		},

		{
			input:  []byte{0xFF, 0x00, 0x00},
			output: []byte{0xFF, 0x00},
		},

		{
			input:  []byte{0xFF, 0x00, 0x01},
			output: []byte{0xFF, 0x01},
		},

		{
			input:  []byte{0xFF, 0x00, 0xFF, 0x00},
			output: []byte{0xFF, 0xFF},
		},

		{
			input:  []byte{0xFF, 0x00, 0xFF, 0xFF, 0x00},
			output: []byte{0xFF, 0xFF, 0xFF},
		},

		{
			input:  []byte{0x00, 0x01, 0x02},
			output: []byte{0x00, 0x01, 0x02},
		},
	}

	for ii, tt := range tests {
		r := bytes.NewReader(tt.input)
		ur := unsynchroniser{Reader: r}
		got := make([]byte, len(tt.output))
		n, err := ur.Read(got)
		if n != len(got) || err != nil {
			t.Errorf("[%d] got: n = %d, err = %v, expected: n = %d, err = nil", ii, n, err, len(got))
		}
		if !reflect.DeepEqual(got, tt.output) {
			t.Errorf("[%d] got: %v, expected %v", ii, got, tt.output)
		}
	}
}

func TestUnsynchroniserSplitReads(t *testing.T) {
	tests := []struct {
		input  []byte
		output []byte
		split  []int
	}{
		{
			input:  []byte{0x00, 0xFF, 0x00},
			output: []byte{0x00, 0xFF},
			split:  []int{1, 1},
		},

		{
			input:  []byte{0xFF, 0x00, 0x01},
			output: []byte{0xFF, 0x01},
			split:  []int{1, 1},
		},

		{
			input:  []byte{0xFF, 0x00, 0x01, 0x02},
			output: []byte{0xFF, 0x01, 0x02},
			split:  []int{1, 1, 1},
		},

		{
			input:  []byte{0xFF, 0x00, 0x01, 0x02},
			output: []byte{0xFF, 0x01, 0x02},
			split:  []int{2, 1},
		},

		{
			input:  []byte{0xFF, 0x00, 0x01, 0x02},
			output: []byte{0xFF, 0x01, 0x02},
			split:  []int{1, 2},
		},
	}

	for ii, tt := range tests {
		r := bytes.NewReader(tt.input)
		ur := unsynchroniser{Reader: r}
		var got []byte
		for i, l := range tt.split {
			chunk := make([]byte, l)
			n, err := ur.Read(chunk)
			if n != len(chunk) || err != nil {
				t.Errorf("[%d : %d] got: n = %d, err = %v, expected: n = %d, err = nil", ii, i, n, err, l)
			}
			got = append(got, chunk...)
		}
		if !reflect.DeepEqual(got, tt.output) {
			t.Errorf("[%d] got: %v, expected %v", ii, got, tt.output)
		}
	}
}

func TestGenreExpension(t *testing.T) {
	var tests = map[string]string{
		"Test":         "Test",
		"((17)":        "(17)",
		"(17) Test":    "Rock Test",
		"(17)Test":     "Rock Test",
		"(17)":         "Rock",
		"Test(17)":     "Test Rock",
		"Test (17)":    "Test Rock",
		"(17)(93)":     "Rock Psychedelic Rock",
		"(17)Test(93)": "Rock Test Psychedelic Rock",
		"(175)":		"Post-Punk",
		"(187)":		"Indie Rock",
		"(191)":		"Psybient",
	}
	for g, r := range tests {
		got := id3v2genre(g)

		if got != r {
			t.Errorf("[%v] got: %v, expected %v", g, got, r)
		}
	}
}

func TestID3v2Boundaries(t *testing.T) {
	for _, tt := range []struct {
		name, input, title string
		wantErr            bool
	}{
		{"known frame overrun", "4944330300000000000b544954320000000200000379", "", true},
		{"exact tag", "4944330300000000000c544954320000000200000379", "y", false},
		{"v22 overrun", "494433020000000000075454320000020079", "", true},
		{"v22 exact", "494433020000000000085454320000020079", "y", false},
		{"short padding", "4944330300000000000d54495432000000020000037900", "y", false},
		{"unsynchronised exact", "4944330300800000000d5449543200000002000000ff00", "ÿ", false},
		{"frame header outside tag", "49443303000000000001544954320000000200000379", "", true},
		{"v23 extended overrun", "4944330300400000000400000006000000000000", "", true},
		{"v24 extended underflow", "4944330400400000000400000000", "", true},
		{"v24 extended overrun", "49443304004000000004000000060000", "", true},
		{"v23 extended exact", "4944330300400000001600000006000000000000544954320000000200000079", "y", false},
		{"v24 extended exact", "49443304004000000012000000060100544954320000000200000079", "y", false},
		{"compression underflow", "4944330300000000000b5052495600000001008000000000", "", true},
		{"indicator truncated", "4944330400000000000d544954320000000300010000000279", "", true},
		{"indicator is not encoded size", "49443304000000000010544954320000000600017f7f7f7f0079", "y", false},
		{"encryption after compression", "4944330300000000000e505249560000000400c000000000ff", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := hex.DecodeString(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			r := bytes.NewReader(b)
			m, err := ReadFrom(r)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want error %v", err, tt.wantErr)
			}
			if err == nil && m.Title() != tt.title {
				t.Fatalf("title = %q, want %q", m.Title(), tt.title)
			}
			// These fixtures all use tag sizes below 128.
			end := int64(10 + b[9])
			if pos, _ := r.Seek(0, 1); pos > end {
				t.Fatalf("read to %d, beyond tag end %d", pos, end)
			}
		})
	}
}
