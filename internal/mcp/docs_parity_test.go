package mcp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The server offers one tool. The focused and expert modes, and the counts of
// their tools, were stated in a dozen places that drifted apart; none of them
// is offered any more, so the published documents must not send a reader to a
// mode that refuses to start.
var retiredMode = regexp.MustCompile(`(?i)--mode\s+(focused|expert)|SAP_MODE\s*[=:]\s*"?(focused|expert)|\b(focused|expert) mode\b|` + "`(focused|expert)`")

func TestPublishedDocsOfferNoRetiredMode(t *testing.T) {
	root := filepath.Join("..", "..")
	files := []string{"README.md", "CLAUDE.md", ".env.example", ".mcp.json.example", filepath.Join("docs", "tools.md"), filepath.Join("docs", "cli.md")}
	more, err := filepath.Glob(filepath.Join(root, "docs", "cli-agents", "*.md"))
	if err != nil || len(more) == 0 {
		t.Fatalf("no docs/cli-agents/*.md found (err=%v)", err)
	}
	for _, f := range files {
		more = append(more, filepath.Join(root, f))
	}
	for _, path := range more {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			// CLAUDE.md says once, for whoever works on the code, that the modes are gone.
			if strings.Contains(line, "not offered any more") {
				continue
			}
			if m := retiredMode.FindString(line); m != "" {
				t.Errorf("%s:%d still offers a retired tool mode (%s):\n  %s", filepath.Base(path), i+1, m, strings.TrimSpace(line))
			}
		}
	}
}

// What the documents say the tool can do is the tool's own help.
func TestToolsDocIsTheHelpOverview(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "tools.md"))
	if err != nil {
		t.Fatal(err)
	}
	help, err := os.ReadFile(filepath.Join("help", "overview.txt"))
	if err != nil {
		t.Fatal(err)
	}
	norm := func(b []byte) string { return strings.ReplaceAll(strings.TrimSpace(string(b)), "\r\n", "\n") }
	if !strings.Contains(norm(doc), norm(help)) {
		t.Error("docs/tools.md no longer holds help/overview.txt: generate it again")
	}
}
