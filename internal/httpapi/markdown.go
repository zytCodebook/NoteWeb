package httpapi

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"strings"
	"unicode"

	"devknowledge/internal/fsroot"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

func renderMarkdown(data []byte, workspace, note string, projects ...string) (string, error) {
	links := readerLinks{workspace: workspace, note: note}
	if len(projects) > 0 {
		links.project = projects[0]
	}
	markdown := goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.Strikethrough),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(&links, 100))),
	)
	var result bytes.Buffer
	err := markdown.Convert(data, &result)
	return result.String(), err
}

type readerLinks struct {
	workspace string
	note      string
	project   string
}

func (r *readerLinks) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(ast.KindLink, r.link)
	register.Register(ast.KindAutoLink, r.autoLink)
	register.Register(ast.KindImage, r.image)
	register.Register(ast.KindRawHTML, inertHTML)
	register.Register(ast.KindHTMLBlock, inertHTML)
}

func (r *readerLinks) link(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, writeHTML(w, `</a>`)
	}
	return ast.WalkContinue, writeHTML(w, r.anchor(string(node.(*ast.Link).Destination)))
}

func (r *readerLinks) autoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	link := node.(*ast.AutoLink)
	return ast.WalkContinue, writeHTML(w, r.anchor(string(link.URL(source)))+html.EscapeString(string(link.Label(source)))+`</a>`)
}

func (r *readerLinks) image(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	image := node.(*ast.Image)
	alt := html.EscapeString(string(image.Text(source)))
	target := ""
	if parsed := parseReference(string(image.Destination)); parsed != nil && localReference(parsed) && parsed.Fragment == "" {
		target = relativeResource(r.note, parsed.Path)
	}
	if fsroot.RasterType(target) == "" {
		return ast.WalkSkipChildren, writeHTML(w, `<span class="markdown-image">[图片不可显示：`+alt+`]</span>`)
	}
	query := url.Values{"notePath": {r.note}, "relativePath": {target}}
	if r.project != "" {
		query.Set("projectId", r.project)
	}
	address := url.URL{Path: "/api/workspaces/" + r.workspace + "/image", RawQuery: query.Encode()}
	return ast.WalkSkipChildren, writeHTML(w, `<span class="markdown-asset"><img loading="lazy" decoding="async" src="`+
		html.EscapeString(address.String())+`" alt="`+alt+`"><span hidden>图片无法读取：`+alt+`</span></span>`)
}

func inertHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	escaped := html.EscapeString(string(node.Text(source)))
	if node.Kind() == ast.KindHTMLBlock {
		return ast.WalkSkipChildren, writeHTML(w, `<pre class="markdown-inert-html"><code>`+escaped+`</code></pre>`)
	}
	return ast.WalkSkipChildren, writeHTML(w, `<code class="markdown-inert-html">`+escaped+`</code>`)
}

func writeHTML(w util.BufWriter, markup string) error {
	_, err := w.WriteString(markup)
	return err
}

func (r *readerLinks) anchor(raw string) string {
	const blocked = `<a href="#" data-blocked-link>`
	parsed := parseReference(raw)
	if parsed == nil {
		return blocked
	}
	if (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Hostname() != "" {
		return `<a target="_blank" rel="noopener noreferrer" href="` + html.EscapeString(parsed.String()) + `">`
	}
	if !localReference(parsed) {
		return blocked
	}
	if parsed.Path == "" {
		if parsed.Fragment == "" {
			return blocked
		}
		fragment := (&url.URL{Fragment: parsed.Fragment}).String()
		return `<a href="` + html.EscapeString(fragment) + `" data-heading-link>`
	}
	target := relativeResource(r.note, parsed.Path)
	if !fsroot.IsMarkdown(target) {
		return blocked
	}
	address := url.URL{Path: "/knowledge/" + r.workspace, RawQuery: url.Values{"note": {target}}.Encode(), Fragment: parsed.Fragment}
	return `<a href="` + html.EscapeString(address.String()) + `" data-workspace-link>`
}

func parseReference(raw string) *url.URL {
	raw = html.UnescapeString(raw)
	if strings.ContainsAny(raw, `\`) || strings.ContainsFunc(raw, unicode.IsControl) || strings.HasPrefix(raw, "//") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil {
		return nil
	}
	return parsed
}

func localReference(parsed *url.URL) bool {
	return parsed.Scheme == "" && parsed.Host == "" && parsed.RawQuery == "" && !parsed.ForceQuery &&
		!strings.HasPrefix(parsed.Path, "/") && !strings.Contains(strings.ToLower(parsed.EscapedPath()), "%2f")
}

func relativeResource(note, link string) string {
	var segments []string
	if dir := path.Dir(note); dir != "." {
		segments = strings.Split(dir, "/")
	}
	for _, part := range strings.Split(link, "/") {
		switch part {
		case ".":
		case "..":
			if len(segments) == 0 {
				return ""
			}
			segments = segments[:len(segments)-1]
		default:
			if fsroot.ValidateRelative(part, false) != nil {
				return ""
			}
			segments = append(segments, part)
		}
	}
	result := strings.Join(segments, "/")
	if fsroot.ValidateRelative(result, false) != nil {
		return ""
	}
	return result
}
