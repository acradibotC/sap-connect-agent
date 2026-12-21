package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func projectFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"README.md":           "# Demo\n",
		".sap/naming.yaml":    "status: draft\n",
		"docs/guide.md":       "## Guide\n",
		"bin/tool.exe":        "MZ\x00\x01",
		"node_modules/x/a.js": "x",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestListProjectFolderFoldersFirstAndSkipsDependencies(t *testing.T) {
	dir := projectFixture(t)
	got, err := listProjectFolder(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != ".sap,bin,docs,README.md" {
		t.Fatalf("entries %v", names)
	}
	sub, err := listProjectFolder(dir, "docs")
	if err != nil || len(sub.Entries) != 1 || sub.Entries[0].Path != "docs/guide.md" || sub.Entries[0].Size == 0 {
		t.Fatalf("docs: %+v %v", sub, err)
	}
}

func TestReadProjectFileTextBinaryAndOutside(t *testing.T) {
	dir := projectFixture(t)
	md, err := readProjectFile(dir, "docs/guide.md")
	if err != nil || md.Text != "## Guide\n" || md.Binary {
		t.Fatalf("md: %+v %v", md, err)
	}
	bin, err := readProjectFile(dir, "bin/tool.exe")
	if err != nil || !bin.Binary || bin.Text != "" {
		t.Fatalf("binary: %+v %v", bin, err)
	}
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(outside) })
	for _, p := range []string{"../secret.txt", "docs/../../secret.txt", outside, "/etc/hosts", `..\secret.txt`} {
		if _, err := readProjectFile(dir, p); err == nil {
			t.Fatalf("%q outside the project must be refused", p)
		}
		if _, err := listProjectFolder(dir, p); err == nil {
			t.Fatalf("listing %q outside the project must be refused", p)
		}
	}
	if _, err := readProjectFile(dir, "docs"); err == nil {
		t.Fatal("a folder is not a file")
	}
}

func TestReadProjectFileRefusesALinkOut(t *testing.T) {
	dir := projectFixture(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.md"), []byte("out"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks need privileges here:", err)
	}
	if _, err := readProjectFile(dir, "link/x.md"); err == nil {
		t.Fatal("a link out of the project must be refused")
	}
}
