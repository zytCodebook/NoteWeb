package notemeta

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadOnlyMetadataAndFieldIsolation(t *testing.T) {
	input := []byte("\xef\xbb\xbf---\r\ntitle: " + strings.Repeat("题", 515) + "\r\nnote_id: " + strings.Repeat("x", 27) +
		"\r\ntags: [É, É, " + strings.Repeat("标", 129) + ", 123, Valid]\r\n---\r\n\r\n# Heading\r\n[inside](../Other.md#heading) [escaped](../../Outside.md) [too far](" + strings.Repeat("x", 513) + ".md)\r\n[remote](https://invalid.example/x.md)\r\n")
	before := bytes.Clone(input)
	note := Parse("nested/Note.md", input)
	if utf8.RuneCountInString(note.Title) != 512 || !utf8.ValidString(note.Title) || note.ID != nil || len(note.FrontMatter) == 0 {
		t.Fatalf("invalid title or advisory field handling: %+v", note.Diagnostics)
	}
	if got := strings.Join(note.Tags, ","); got != "é,valid" {
		t.Fatalf("normalized tags = %q", got)
	}
	if len(note.Links) != 1 || note.Links[0].Path != "Other.md" {
		t.Fatalf("invalid link containment: %+v", note.Links)
	}
	for _, code := range []string{"title_truncated", "invalid_note_id", "invalid_tag", "invalid_link"} {
		if !strings.Contains(strings.Join(note.Diagnostics, ","), code) {
			t.Errorf("missing %s", code)
		}
	}
	if !strings.HasPrefix(note.Body, "\r\n# Heading") || strings.Contains(note.Body, "note_id:") || !bytes.Equal(input, before) {
		t.Fatal("body/metadata isolation or unchanged source failed")
	}
}

func TestPlainAndMalformedMarkdownRemainIndexable(t *testing.T) {
	for _, tc := range []struct {
		body, title string
		malformed   bool
	}{
		{"# First *heading*\nBody", "First heading", false},
		{"body without a heading", "File.md", false},
		{"---\ntags: [bad\n---\n# Recover this body", "Recover this body", true},
	} {
		got := Parse("File.md", []byte(tc.body))
		if got.Title != tc.title || got.FrontMatter != nil || (len(got.Diagnostics) != 0) != tc.malformed || got.Body == "" {
			t.Errorf("unexpected parse: %+v", got)
		}
	}
}
