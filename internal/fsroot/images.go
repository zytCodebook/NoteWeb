package fsroot

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"strings"

	_ "golang.org/x/image/webp"
)

var ErrImage = errors.New("unsupported raster image")

const MaxImageBytes = 10 << 20

func RasterType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		return "png"
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".webp":
		return "webp"
	default:
		return ""
	}
}

func (r Registration) ReadImage(name string) ([]byte, string, error) {
	format := RasterType(name)
	if format == "" {
		return nil, "", ErrImage
	}
	file, err := r.open(name, false)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if err := rasterConfig(data, format); err != nil {
		return nil, "", ErrImage
	}
	return data, "image/" + format, nil
}

func ValidateRaster(data []byte, format string) error {
	if len(data) > MaxImageBytes || !staticRaster(data, format) || rasterConfig(data, format) != nil {
		return ErrImage
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return ErrImage
	}
	return nil
}

func rasterConfig(data []byte, format string) error {
	if len(data) > MaxImageBytes {
		return ErrImage
	}
	config, actual, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || actual != format || config.Width <= 0 || config.Height <= 0 || config.Width > 4096 || config.Height > 4096 {
		return ErrImage
	}
	return nil
}

func staticRaster(data []byte, format string) bool {
	switch format {
	case "png":
		if len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
			return false
		}
		for remaining := data[8:]; len(remaining) >= 12; {
			length := uint64(binary.BigEndian.Uint32(remaining))
			if length+12 > uint64(len(remaining)) {
				return false
			}
			switch string(remaining[4:8]) {
			case "acTL", "fcTL", "fdAT":
				return false
			case "IEND":
				return length == 0 && len(remaining) == 12
			}
			remaining = remaining[length+12:]
		}
	case "webp":
		if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" || uint64(binary.LittleEndian.Uint32(data[4:]))+8 != uint64(len(data)) {
			return false
		}
		remaining := data[12:]
		for len(remaining) >= 8 {
			length := uint64(binary.LittleEndian.Uint32(remaining[4:]))
			padded := length + length%2
			if padded+8 > uint64(len(remaining)) {
				return false
			}
			switch string(remaining[:4]) {
			case "ANIM", "ANMF":
				return false
			case "VP8X":
				if length != 10 || remaining[8]&2 != 0 {
					return false
				}
			}
			remaining = remaining[padded+8:]
		}
		return len(remaining) == 0
	case "jpeg":
		return len(data) >= 4 && bytes.Equal(data[len(data)-2:], []byte{0xff, 0xd9})
	}
	return false
}

func (r Registration) ImageIdentity(name string) (Identity, error) {
	if RasterType(name) == "" {
		return Identity{}, ErrImage
	}
	file, err := r.open(name, false)
	if err != nil {
		return Identity{}, err
	}
	defer file.Close()
	return identify(file)
}
