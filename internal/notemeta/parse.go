package notemeta

import (
	"bytes"
	"encoding/json"
	"html"
	"net/url"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"devknowledge/internal/fsroot"
	"github.com/goccy/go-yaml"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"golang.org/x/text/unicode/norm"
)

type Link struct{ Text, Path string }

type Note struct {
	Title, Body string
	ID          *string
	FrontMatter json.RawMessage
	Tags        []string
	Links       []Link
	Diagnostics []string
}

func Tag(value string) (string, bool) {
	value = norm.NFC.String(strings.ToLower(norm.NFC.String(strings.TrimSpace(value))))
	return value, value != "" && utf8.RuneCountInString(value) <= 128 && !strings.ContainsFunc(value, unicode.IsControl)
}

func Parse(name string, source []byte) Note {
	source = bytes.TrimPrefix(source, []byte{0xef, 0xbb, 0xbf})
	front, body, present, valid := splitFront(source)
	note := Note{Body: string(body)}
	if present {
		var fields map[string]any
		if !valid || len(front) > 64<<10 || yaml.Unmarshal(front, &fields) != nil {
			note.Diagnostics = append(note.Diagnostics, "invalid_front_matter")
		} else {
			note.parseFront(fields)
		}
	}
	root := goldmark.DefaultParser().Parse(text.NewReader(body))
	seen := map[string]bool{}
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch item := node.(type) {
		case *ast.Heading:
			if note.Title == "" {
				note.Title = strings.TrimSpace(string(item.Text(body)))
			}
		case *ast.Link:
			raw := html.UnescapeString(string(item.Destination))
			target, local := linkTarget(name, raw)
			if !local || seen[raw] {
				break
			}
			seen[raw] = true
			if target == "" || utf8.RuneCountInString(raw) > 512 || strings.ContainsFunc(raw, unicode.IsControl) {
				note.Diagnostics = append(note.Diagnostics, "invalid_link")
			} else {
				note.Links = append(note.Links, Link{raw, target})
			}
		}
		return ast.WalkContinue, nil
	})
	if note.Title == "" {
		note.Title = path.Base(name)
	}
	if runes := []rune(note.Title); len(runes) > 512 {
		note.Title = string(runes[:512])
		note.Diagnostics = append(note.Diagnostics, "title_truncated")
	}
	return note
}

func (n *Note) parseFront(fields map[string]any) {
	if fields == nil {
		fields = map[string]any{}
	}
	n.FrontMatter, _ = json.Marshal(fields)
	if value, ok := fields["title"].(string); ok {
		n.Title = strings.TrimSpace(value)
	}
	if raw, ok := fields["note_id"]; ok {
		if value, ok := raw.(string); ok && strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= 26 && !strings.ContainsFunc(value, unicode.IsControl) {
			n.ID = &value
		} else {
			n.Diagnostics = append(n.Diagnostics, "invalid_note_id")
		}
	}
	if raw, ok := fields["tags"]; ok {
		list, valid := raw.([]any)
		if !valid {
			n.Diagnostics = append(n.Diagnostics, "invalid_tags")
			return
		}
		seen := map[string]bool{}
		for _, item := range list {
			value, ok := item.(string)
			name, valid := Tag(value)
			if !ok || !valid {
				n.Diagnostics = append(n.Diagnostics, "invalid_tag")
				continue
			}
			if !seen[name] {
				n.Tags = append(n.Tags, name)
				seen[name] = true
			}
		}
	}
}

func splitFront(source []byte) (front, body []byte, present, valid bool) {
	line, remaining, ok := bytes.Cut(source, []byte{'\n'})
	if !ok || string(bytes.TrimSuffix(line, []byte{'\r'})) != "---" {
		return nil, source, false, true
	}
	for offset := 0; offset < len(remaining); {
		line, tail, found := bytes.Cut(remaining[offset:], []byte{'\n'})
		delimiter := string(bytes.TrimSuffix(line, []byte{'\r'}))
		if delimiter == "---" || delimiter == "..." {
			return remaining[:offset], tail, true, true
		}
		if !found {
			break
		}
		offset += len(line) + 1
	}
	return nil, source, true, false
}

func linkTarget(name, raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", true
	}
	if u.Scheme != "" || u.Host != "" || u.Path == "" {
		return "", false
	}
	if strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, `\`) || u.RawQuery != "" || u.ForceQuery || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return "", true
	}
	target := path.Join(path.Dir(name), u.Path)
	if fsroot.ValidateRelative(target, false) != nil {
		return "", true
	}
	if !fsroot.IsMarkdown(target) {
		return "", false
	}
	return target, true
}
