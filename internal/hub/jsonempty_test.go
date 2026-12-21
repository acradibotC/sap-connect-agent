package hub

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteJSONSendsEmptyListsNotNull(t *testing.T) {
	type inner struct {
		Tags []string          `json:"tags"`
		Meta map[string]string `json:"meta"`
	}
	type outer struct {
		Items  []inner          `json:"items"`
		Ptr    *inner           `json:"ptr"`
		Any    any              `json:"any"`
		When   time.Time        `json:"when"`
		Raw    json.RawMessage  `json:"raw,omitempty"`
		Bytes  []byte           `json:"bytes"`
		Nested map[string]inner `json:"nested"`
		Nil    *inner           `json:"nil"`
	}
	shared := []inner{{}}
	v := outer{Items: shared, Ptr: &inner{}, Any: inner{}, Nested: map[string]inner{"a": {}}}
	rec := httptest.NewRecorder()
	writeJSON(rec, v)
	got := strings.TrimSpace(rec.Body.String())
	want := `{"items":[{"tags":[],"meta":{}}],"ptr":{"tags":[],"meta":{}},"any":{"tags":[],"meta":{}},"when":"0001-01-01T00:00:00Z","bytes":"","nested":{"a":{"tags":[],"meta":{}}},"nil":null}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// what was given is not changed
	if shared[0].Tags != nil || v.Ptr.Tags != nil || v.Nested["a"].Tags != nil {
		t.Fatal("the value written must not be changed")
	}

	rec = httptest.NewRecorder()
	var none []Candidate
	writeJSON(rec, none)
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("an empty list must be [], got %s", rec.Body.String())
	}
}

// A machine whose ~/.claude.json has no sca-m server: the import list is [].
func TestListImportWithNoVspServerIsAnEmptyList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"other":{"command":"node"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	(&UI{}).listImport(rec, httptest.NewRequest("GET", "/api/import", nil))
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

// A machine where Claude Code never wrote ~/.claude.json: nothing to import, no error.
func TestListImportWithoutClaudeSettingsIsAnEmptyList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData"))
	rec := httptest.NewRecorder()
	(&UI{}).listImport(rec, httptest.NewRequest("GET", "/api/import", nil))
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}
