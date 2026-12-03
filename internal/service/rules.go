package service

import (
	"context"
	"path"
	"runtime"
	"strings"
	"unicode/utf8"

	"devknowledge/internal/notemeta"
)

type RuleSource struct {
	Markdown string `json:"markdown"`
	Revision uint64 `json:"revision"`
}

type RulesView struct {
	Global  RuleSource  `json:"globalRules"`
	Project *RuleSource `json:"projectRules,omitempty"`
}

type RulesUpdate struct {
	Markdown         *string `json:"markdown"`
	ExpectedRevision *uint64 `json:"expectedRevision"`
}

type RulesPreviewRequest struct {
	RelativePaths    []string `json:"relativePaths"`
	ExpectedRevision *uint64  `json:"expectedRevision,omitempty"`
}

type RuleReference struct {
	Title        string `json:"title"`
	RelativePath string `json:"relativePath"`
	Target       string `json:"target"`
}

type RulesPreview struct {
	Markdown            string          `json:"markdown"`
	SuggestedPath       *string         `json:"suggestedPath"`
	ReferencedDocuments []RuleReference `json:"referencedDocuments"`
}

func validRuleSource(r RuleSource) bool {
	return len(r.Markdown) <= 256<<10 && utf8.ValidString(r.Markdown) && !strings.ContainsRune(r.Markdown, 0) && (r.Revision != 0 || r.Markdown == "")
}

func (c *catalog) rules(id string) (RulesView, error) {
	var rules RulesView
	if c.GlobalRules != nil {
		rules.Global = *c.GlobalRules
	}
	if id != "" {
		p, err := c.project(id)
		if err != nil {
			return RulesView{}, err
		}
		rules.Project = &p.Rules
	}
	return rules, nil
}

func (s *Workspaces) Rules(id string) (RulesView, error) {
	state, err := s.load()
	if err != nil {
		return RulesView{}, err
	}
	return state.rules(id)
}

func (s *Workspaces) UpdateRules(ctx context.Context, id string, req RulesUpdate) (RulesView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.health(ctx).RequireWritable(); err != nil {
		return RulesView{}, err
	}
	state, err := s.load()
	if err != nil {
		return RulesView{}, err
	}
	view, err := state.rules(id)
	if err != nil {
		return RulesView{}, err
	}
	source := &view.Global
	if view.Project != nil {
		source = view.Project
	}
	if err := checkRevision(req.ExpectedRevision, source.Revision); err != nil {
		return RulesView{}, err
	}
	if req.Markdown == nil {
		return RulesView{}, ErrInvalidProject
	}
	source.Revision++
	source.Markdown = *req.Markdown
	if !validRuleSource(*source) {
		return RulesView{}, ErrInvalidProject
	}
	if id == "" {
		state.GlobalRules = source
	}
	return view, s.publishCatalog(state)
}

func (s *Workspaces) PreviewRules(id string, req RulesPreviewRequest) (RulesPreview, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state, err := s.load()
	if err != nil {
		return RulesPreview{}, err
	}
	p, err := state.project(id)
	if err != nil {
		return RulesPreview{}, err
	}
	if req.ExpectedRevision != nil && *req.ExpectedRevision != p.Revision {
		return RulesPreview{}, ErrProjectRevision
	}
	if len(req.RelativePaths) > 128 {
		return RulesPreview{}, ErrInvalidProject
	}
	view, err := state.rules(id)
	if err != nil {
		return RulesPreview{}, err
	}
	result := RulesPreview{ReferencedDocuments: []RuleReference{}}
	if p.Binding != nil {
		target := path.Join(p.Binding.directory(), "AGENTS.md")
		result.SuggestedPath = &target
	}
	var text strings.Builder
	text.WriteString("# AGENTS.md\n\n## Global rules\n\n")
	writeRules(&text, view.Global.Markdown)
	text.WriteString("## Project rules\n\n")
	writeRules(&text, p.Rules.Markdown)
	if len(req.RelativePaths) > 0 {
		workspace, err := state.boundWorkspace(p)
		if err != nil {
			return RulesPreview{}, err
		}
		dir := p.Binding.directory()
		text.WriteString("## Referenced documents\n\n")
		seen := map[string]bool{}
		for _, name := range req.RelativePaths {
			if editPath(name) != nil || !inProject(dir, name, false) {
				return RulesPreview{}, ErrEditScope
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			body, err := workspace.Root.ReadMarkdown(name)
			if err != nil {
				return RulesPreview{}, err
			}
			title := strings.Join(strings.Fields(notemeta.Parse(name, body).Title), " ")
			relative := name
			if dir != "" {
				relative = strings.TrimPrefix(name, dir+"/")
			}
			target := encodeRuleTarget(relative)
			result.ReferencedDocuments = append(result.ReferencedDocuments, RuleReference{title, relative, target})
			text.WriteString("- [" + escapeRuleTitle(title) + "](" + target + ")\n")
		}
	}
	result.Markdown = strings.TrimRight(text.String(), "\n") + "\n"
	// Plain-text clipboard writes on Windows use CRLF. Publish the preview
	// with the same line endings so copying and downloading yield equal bytes.
	if runtime.GOOS == "windows" {
		result.Markdown = strings.ReplaceAll(result.Markdown, "\n", "\r\n")
	}
	return result, nil
}

func writeRules(out *strings.Builder, source string) {
	if source != "" {
		out.WriteString(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(source))
		out.WriteString("\n\n")
	}
}

func escapeRuleTitle(title string) string {
	var b strings.Builder
	for _, r := range title {
		if strings.ContainsRune(`\[]()!*_{}#<>`+"`&", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func encodeRuleTarget(relative string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(relative); i++ {
		c := relative[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~/", rune(c)) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
