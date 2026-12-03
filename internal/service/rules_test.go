package service

import (
	"net/url"
	"testing"
)

func TestRuleReferenceEncoding(t *testing.T) {
	const path = "space here/folder (old)/name%#?.md"
	const target = "space%20here/folder%20%28old%29/name%25%23%3F.md"
	if got := encodeRuleTarget(path); got != target {
		t.Fatalf("encodeRuleTarget = %q, want %q", got, target)
	}
	if got, err := url.PathUnescape(target); err != nil || got != path {
		t.Fatalf("PathUnescape = %q, %v", got, err)
	}
	if got := escapeRuleTitle(`A [link] (title) \path`); got != `A \[link\] \(title\) \\path` {
		t.Fatalf("escapeRuleTitle = %q", got)
	}
}
