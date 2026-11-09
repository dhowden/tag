// Copyright 2015, David Howden
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tag

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"strconv"
	"strings"
)

var atomTypes = map[int]string{
	0:  "implicit", // automatic based on atom name
	1:  "text",
	13: "jpeg",
	14: "png",
	21: "uint8",
}

// NB: atoms does not include "----", this is handled separately
var atoms = atomNames(map[string]string{
	"\xa9alb": "album",
	"\xa9art": "artist",
	"\xa9ART": "artist",
	"aART":    "album_artist",
	"\xa9day": "year",
	"\xa9nam": "title",
	"\xa9gen": "genre",
	"trkn":    "track",
	"\xa9wrt": "composer",
	"\xa9too": "encoder",
	"cprt":    "copyright",
	"covr":    "picture",
	"\xa9grp": "grouping",
	"keyw":    "keyword",
	"\xa9lyr": "lyrics",
	"\xa9cmt": "comment",
	"tmpo":    "tempo",
	"cpil":    "compilation",
	"disk":    "disc",
})

var means = map[string]bool{
	"com.apple.iTunes":          true,
	"com.mixedinkey.mixedinkey": true,
	"com.serato.dj":             true,
}

// Detect PNG image if "implicit" class is used
var pngHeader = []byte{137, 80, 78, 71, 13, 10, 26, 10}

type atomNames map[string]string

func (f atomNames) Name(n string) []string {
	res := make([]string, 1)
	for k, v := range f {
		if v == n {
			res = append(res, k)
		}
	}
	return res
}

// metadataMP4 is the implementation of Metadata for MP4 tag (atom) data.
type metadataMP4 struct {
	fileType FileType
	data     map[string]interface{}
}

// ReadAtoms reads MP4 metadata atoms from the io.ReadSeeker into a Metadata, returning
// non-nil error if there was a problem.
func ReadAtoms(r io.ReadSeeker) (Metadata, error) {
	m := metadataMP4{
		data:     make(map[string]interface{}),
		fileType: UnknownFileType,
	}
	start, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	if _, err = r.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	err = m.readAtoms(r, end, false, true)
	return m, err
}

func (m metadataMP4) readAtoms(r io.ReadSeeker, end int64, items, topLevel bool) error {
	for {
		start, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		if start == end {
			return nil
		}
		if start > end {
			return fmt.Errorf("atom outside parent")
		}
		name, size, headerSize, err := readAtomHeader(r, uint64(end-start), topLevel)
		if err != nil {
			return err
		}
		atomEnd := start + int64(size)
		payloadSize := size - headerSize

		switch name {
		case "meta":
			// FullBox version and flags.
			if payloadSize < 4 {
				return fmt.Errorf("meta atom missing version and flags")
			}
			_, err := readBytes(r, 4)
			if err != nil {
				return err
			}
			fallthrough

		case "moov", "udta", "ilst":
			if err := m.readAtoms(r, atomEnd, name == "ilst", false); err != nil {
				return err
			}
			continue
		}

		_, ok := atoms[name]
		var data []string
		if items && name == "----" {
			name, data, err = readCustomAtom(r, payloadSize)
			if err != nil {
				return err
			}

			if name != "----" {
				ok = true
			}
		}

		if items && ok {
			if err := m.readAtomData(r, name, payloadSize, data); err != nil {
				return err
			}
		}

		if _, err = r.Seek(atomEnd, io.SeekStart); err != nil {
			return err
		}
	}
}

func (m metadataMP4) readAtomData(r io.ReadSeeker, name string, size uint64, processedData []string) error {
	var b []byte
	var contentType string
	if len(processedData) > 0 {
		b = []byte(strings.Join(processedData, ";")) // add delimiter if multiple data fields
		contentType = "text"
	} else {
		dataName, dataSize, headerSize, err := readAtomHeader(r, size, false)
		if err != nil {
			return err
		}
		if dataName != "data" {
			return fmt.Errorf("expected data atom, got %q", dataName)
		}
		size = dataSize - headerSize
		if uint64(uint(size)) != size {
			return fmt.Errorf("atom data size cannot be represented: %d", size)
		}
		b, err = readBytes(r, uint(size))
		if err != nil {
			return err
		}
		if len(b) < 4 {
			return fmt.Errorf("invalid encoding: expected at least %d bytes, for class, got %d", 4, len(b))
		}
		class := getInt(b[1:4])
		var ok bool
		contentType, ok = atomTypes[class]
		if !ok {
			return fmt.Errorf("invalid content type: %v (%x) (%x)", class, b[1:4], b)
		}

		// 4: atom version (1 byte) + atom flags (3 bytes)
		// 4: NULL (usually locale indicator)
		if len(b) < 8 {
			return fmt.Errorf("invalid encoding: expected at least %d bytes, for atom version and flags, got %d", 8, len(b))
		}
		b = b[8:]
	}

	if name == "trkn" || name == "disk" {
		if len(b) < 6 {
			return fmt.Errorf("invalid encoding: expected at least %d bytes, for track and disk numbers, got %d", 6, len(b))
		}

		m.data[name] = int(b[3])
		m.data[name+"_count"] = int(b[5])
		return nil
	}

	if contentType == "implicit" {
		if name == "covr" {
			if bytes.HasPrefix(b, pngHeader) {
				contentType = "png"
			}
			// TODO(dhowden): Detect JPEG formats too (harder).
		}
	}

	var data interface{}
	switch contentType {
	case "implicit":
		if _, ok := atoms[name]; ok {
			return fmt.Errorf("unhandled implicit content type for required atom: %q", name)
		}
		return nil

	case "text":
		data = string(b)

	case "uint8":
		if len(b) < 1 {
			return fmt.Errorf("invalid encoding: expected at least %d bytes, for integer tag data, got %d", 1, len(b))
		}
		data = getInt(b[:1])

	case "jpeg", "png":
		data = &Picture{
			Ext:      contentType,
			MIMEType: "image/" + contentType,
			Data:     b,
		}
	}
	m.data[name] = data

	return nil
}

func readAtomHeader(r io.Reader, remaining uint64, topLevel bool) (name string, size, headerSize uint64, err error) {
	if remaining < 8 {
		err = io.ErrUnexpectedEOF
		return
	}
	var shortSize uint32
	err = binary.Read(r, binary.BigEndian, &shortSize)
	if err != nil {
		return
	}
	name, err = readString(r, 4)
	if err != nil {
		return
	}
	headerSize = 8
	size = uint64(shortSize)
	switch size {
	case 0:
		if !topLevel {
			err = fmt.Errorf("zero-sized atom is only valid at top level")
			return
		}
		size = remaining
	case 1:
		headerSize = 16
		if remaining < headerSize {
			err = io.ErrUnexpectedEOF
			return
		}
		err = binary.Read(r, binary.BigEndian, &size)
		if err != nil {
			return
		}
	}
	if size < headerSize || size > remaining {
		err = fmt.Errorf("invalid atom size %d (header %d, remaining %d)", size, headerSize, remaining)
	}
	return
}

// Generic atom.
// Should have 3 sub atoms : mean, name and data.
// We check that mean is "com.apple.iTunes" or others and we use the subname as
// the name, and move to the data atom.
// Data atom could have multiple data values, each with a header.
// All subatoms must fit inside the "----" payload.
func readCustomAtom(r io.ReadSeeker, size uint64) (_ string, data []string, _ error) {
	subNames := make(map[string]string)

	for size > 0 {
		subName, subSize, headerSize, err := readAtomHeader(r, size, false)
		if err != nil {
			return "", nil, err
		}

		// Remove the size of the atom from the size counter
		size -= subSize
		payloadSize := subSize - headerSize
		if uint64(uint(payloadSize)) != payloadSize {
			return "", nil, fmt.Errorf("custom atom data size cannot be represented: %d", payloadSize)
		}

		b, err := readBytes(r, uint(payloadSize))
		if err != nil {
			return "", nil, err
		}

		if len(b) < 4 {
			return "", nil, fmt.Errorf("invalid encoding: expected at least %d bytes, got %d", 4, len(b))
		}
		switch subName {
		case "mean", "name":
			subNames[subName] = string(b[4:])
		case "data":
			data = append(data, string(b[4:]))
		}
	}

	if !means[subNames["mean"]] || subNames["name"] == "" || len(data) == 0 {
		return "----", nil, nil
	}

	return subNames["name"], data, nil
}

func (metadataMP4) Format() Format       { return MP4 }
func (m metadataMP4) FileType() FileType { return m.fileType }

func (m metadataMP4) Raw() map[string]interface{} { return m.data }

func (m metadataMP4) getString(n []string) string {
	for _, k := range n {
		if x, ok := m.data[k]; ok {
			return x.(string)
		}
	}
	return ""
}

func (m metadataMP4) getInt(n []string) int {
	for _, k := range n {
		if x, ok := m.data[k]; ok {
			return x.(int)
		}
	}
	return 0
}

func (m metadataMP4) Title() string {
	return m.getString(atoms.Name("title"))
}

func (m metadataMP4) Artist() string {
	return m.getString(atoms.Name("artist"))
}

func (m metadataMP4) Album() string {
	return m.getString(atoms.Name("album"))
}

func (m metadataMP4) AlbumArtist() string {
	return m.getString(atoms.Name("album_artist"))
}

func (m metadataMP4) Composer() string {
	return m.getString(atoms.Name("composer"))
}

func (m metadataMP4) Genre() string {
	return m.getString(atoms.Name("genre"))
}

func (m metadataMP4) Year() int {
	date := m.getString(atoms.Name("year"))
	if len(date) >= 4 {
		year, _ := strconv.Atoi(date[:4])
		return year
	}
	return 0
}

func (m metadataMP4) Track() (int, int) {
	x := m.getInt([]string{"trkn"})
	if n, ok := m.data["trkn_count"]; ok {
		return x, n.(int)
	}
	return x, 0
}

func (m metadataMP4) Disc() (int, int) {
	x := m.getInt([]string{"disk"})
	if n, ok := m.data["disk_count"]; ok {
		return x, n.(int)
	}
	return x, 0
}

func (m metadataMP4) Lyrics() string {
	t, ok := m.data["\xa9lyr"]
	if !ok {
		return ""
	}
	return t.(string)
}

func (m metadataMP4) Comment() string {
	t, ok := m.data["\xa9cmt"]
	if !ok {
		return ""
	}
	return t.(string)
}

func (m metadataMP4) Picture() *Picture {
	v, ok := m.data["covr"]
	if !ok {
		return nil
	}
	p, _ := v.(*Picture)
	return p
}
