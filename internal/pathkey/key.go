package pathkey

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	WindowsCI        = "win-ci"
	POSIXCI          = "posix-ci"
	POSIXCS          = "posix-cs"
	ntfsSystemPrefix = "ntfs-rtlupcase-sha256-"
)

var ErrCollision = errors.New("E_PATH_KEY_COLLISION")
var ErrInvalid = errors.New("invalid canonical path key input")

type Version struct {
	Profile string
	Fold    string
}

type Codec struct {
	version Version
	fold    func(string) string
}

func ByteExact() Codec {
	return Codec{Version{POSIXCS, "utf8-bytes-v1"}, func(s string) string { return s }}
}

func POSIXFold() Codec {
	return Codec{Version{POSIXCI, "nfc-" + norm.Version + "-lower-" + unicode.Version + "-v1"}, func(s string) string {
		return strings.Map(unicode.ToLower, norm.NFC.String(s))
	}}
}

// NTFS encodes using a trusted, externally verified UTF-16 uppercase table.
// Constructing a codec does not attest that a volume uses the table.
func NTFS(data []byte) (Codec, error) {
	return ntfs(data, "ntfs-upcase-sha256-")
}

// NTFSSystem uses the system table under the Windows fallback policy.
func NTFSSystem(data []byte) (Codec, error) {
	return ntfs(data, ntfsSystemPrefix)
}

func (c Codec) UsesNTFSSystemTable() bool {
	return c.version.Profile == WindowsCI && strings.HasPrefix(c.version.Fold, ntfsSystemPrefix)
}

func ntfs(data []byte, prefix string) (Codec, error) {
	if len(data) != 2*(1<<16) {
		return Codec{}, ErrInvalid
	}
	table := make([]uint16, 1<<16)
	for i := range table {
		table[i] = binary.LittleEndian.Uint16(data[2*i:])
		if (i >= 0xd800 && i <= 0xdfff && table[i] != uint16(i)) ||
			(i != 0 && (table[i] == 0 || (i < 0xd800 || i > 0xdfff) && table[i] >= 0xd800 && table[i] <= 0xdfff)) {
			return Codec{}, ErrInvalid
		}
	}
	sum := sha256.Sum256(data)
	return Codec{Version{WindowsCI, prefix + hex.EncodeToString(sum[:])}, func(s string) string {
		units := utf16.Encode([]rune(s))
		for i, unit := range units {
			units[i] = table[unit]
		}
		return string(utf16.Decode(units))
	}}, nil
}

func (c Codec) Version() Version { return c.version }

func (c Codec) Bytes(segments []string) ([]byte, error) {
	if c.fold == nil || len(segments) == 0 {
		return nil, ErrInvalid
	}
	result := []byte("dk.pathkey.v2\x00" + c.version.Profile + "\x00" + c.version.Fold + "\x00")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || !utf8.ValidString(segment) ||
			strings.ContainsAny(segment, "\x00/\\") {
			return nil, ErrInvalid
		}
		result = append(result, c.fold(segment)...)
		result = append(result, 0)
	}
	return result, nil
}

func (c Codec) Key(relative string) ([]byte, [32]byte, error) {
	data, err := c.Bytes(strings.Split(relative, "/"))
	return data, sha256.Sum256(data), err
}

func (c Codec) CheckConflict(existing string, candidate []byte) error {
	data, _, err := c.Key(existing)
	if err != nil || !bytes.Equal(data, candidate) {
		return ErrCollision
	}
	return nil
}
