package fsroot

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
)

func TestStaticRasterBounds(t *testing.T) {
	encode := func(width, height int) []byte {
		t.Helper()
		var body bytes.Buffer
		if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
			t.Fatal(err)
		}
		return body.Bytes()
	}
	insert := func(base []byte, kind string, size int) []byte {
		var chunk bytes.Buffer
		chunk.Write(binary.BigEndian.AppendUint32(nil, uint32(size)))
		chunk.WriteString(kind)
		chunk.Write(make([]byte, size))
		chunk.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(chunk.Bytes()[4:])))
		result := append([]byte(nil), base[:len(base)-12]...)
		return append(append(result, chunk.Bytes()...), base[len(base)-12:]...)
	}
	base := encode(1, 1)
	for _, tc := range []struct {
		name, format string
		data         []byte
		ok           bool
	}{
		{"width at limit", "png", encode(4096, 1), true}, {"width over limit", "png", encode(4097, 1), false},
		{"height at limit", "png", encode(1, 4096), true}, {"height over limit", "png", encode(1, 4097), false},
		{"bytes at limit", "png", insert(base, "tEXt", MaxImageBytes-len(base)-12), true},
		{"bytes over limit", "png", insert(base, "tEXt", MaxImageBytes-len(base)-11), false},
		{"animated PNG", "png", insert(base, "acTL", 8), false}, {"truncated PNG", "png", base[:len(base)-1], false},
		{"mismatched media", "jpeg", base, false}, {"SVG", "svg", []byte(`<svg/>`), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateRaster(tc.data, tc.format); (err == nil) != tc.ok {
				t.Fatalf("validation: %v", err)
			}
		})
	}
}
