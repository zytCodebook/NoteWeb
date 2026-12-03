package pathkey

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"testing"
)

func TestV2Bytes(t *testing.T) {
	codec := ByteExact()
	data, hash, err := codec.Key("Café/A.md")
	want := []byte("dk.pathkey.v2\x00posix-cs\x00utf8-bytes-v1\x00Café\x00A.md\x00")
	if err != nil || !bytes.Equal(data, want) || hash != sha256.Sum256(want) {
		t.Fatalf("wrong canonical encoding: %q %v", data, err)
	}
	revision := codec
	revision.version.Fold = "utf8-bytes-v2"
	_, revised, _ := revision.Key("Café/A.md")
	if revised == hash {
		t.Fatal("a fold version change must change the hash")
	}
	for _, path := range []string{"", "a//b", "a/../b", "a\x00b", `a\b`} {
		if _, _, err := codec.Key(path); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid segmentation accepted: %q", path)
		}
	}
}

func TestFoldedConflict(t *testing.T) {
	table := make([]byte, 2*(1<<16))
	for i := 0; i < len(table)/2; i++ {
		binary.LittleEndian.PutUint16(table[2*i:], uint16(i))
	}
	binary.LittleEndian.PutUint16(table[2*'a':], 'A')
	windows, err := NTFS(table)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		codec       Codec
		left, right string
	}{
		{windows, "a.md", "A.md"},
		{POSIXFold(), "Cafe\u0301.md", "café.md"},
		{ByteExact(), "A.md", "A.md"},
	} {
		candidate, _, err := test.codec.Key(test.right)
		if err != nil || test.codec.CheckConflict(test.left, candidate) != nil {
			t.Fatalf("equivalent path rejected under %s", test.codec.Version().Profile)
		}
		if !errors.Is(test.codec.CheckConflict("unrelated.md", candidate), ErrCollision) {
			t.Fatalf("unrelated path merged under %s", test.codec.Version().Profile)
		}
	}
}
