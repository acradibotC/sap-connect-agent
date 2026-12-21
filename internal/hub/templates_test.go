package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateNotes(t *testing.T) {
	dir := t.TempDir()
	book := testBook(t, testSheet([]tc{{"A1", "x", 0}}, ""), nil)
	if err := saveTemplate(dir, "BD.xlsx", book); err != nil {
		t.Fatal(err)
	}
	if err := saveTemplateNotes(dir, "BD.xlsx", TemplateNotes{Kind: "BD", Note: "日本語で", Sheets: []SheetNote{{"設計", "each", " one per screen "}, {"none", "", ""}}}); err != nil {
		t.Fatal(err)
	}
	d, err := describeTemplate(dir, "BD.xlsx")
	if err != nil || d.Kind != "BD" || len(d.Sheets) != 1 || d.Sheets[0].Use != "each" || d.Sheets[0].Note != "one per screen" || len(d.Gone) != 0 {
		t.Fatalf("%+v, %v", d, err)
	}
	// the list on the page: the notes are not a template of their own
	v := viewProject(dir)
	if len(v.Templates) != 1 || v.Templates[0].Kind != "BD" || v.Templates[0].Noted != 1 || !v.Templates[0].Excel {
		t.Errorf("templates %+v", v.Templates)
	}
	// Claude reads them with the workbook, also when that was converted before
	t.Setenv("TMP", t.TempDir())
	t.Setenv("TEMP", os.Getenv("TMP"))
	t.Setenv("TMPDIR", os.Getenv("TMP"))
	file := filepath.Join(dir, ".sap", "templates", "BD.xlsx")
	for range 2 {
		list, err := ReadWorkbook(t.Context(), file, "v", nil)
		if err != nil {
			t.Fatal(err)
		}
		wantAll(t, list, "Kind of document: BD", "Note: 日本語で", "- 設計: one for each object or screen of its kind; one per screen")
	}
	// a new version keeps the notes, the old file goes to .old
	if err := saveTemplate(dir, "BD.xlsx", book); err != nil {
		t.Fatal(err)
	}
	if v := viewProject(dir); v.Templates[0].Old != 1 || v.Templates[0].Noted != 1 {
		t.Errorf("after the replacement %+v", v.Templates)
	}
	if err := retireTemplate(dir, "BD.xlsx"); err != nil {
		t.Fatal(err)
	}
	if v := viewProject(dir); len(v.Templates) != 0 {
		t.Errorf("still there: %+v", v.Templates)
	}
	if old, _ := os.ReadDir(filepath.Join(dir, ".sap", "templates", ".old")); len(old) != 3 {
		t.Errorf("%d files in .old, want 3", len(old))
	}
}

func TestTemplateRefusals(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../x.xlsx", "a/b.xlsx", ".x", "BD.xlsx.yaml", "bad.xlsx"} {
		if err := saveTemplate(dir, name, []byte("no workbook")); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := saveTemplateNotes(dir, "none.xlsx", TemplateNotes{}); err == nil {
		t.Error("notes on a template that is not there")
	}
	if err := (TemplateNotes{Sheets: []SheetNote{{"a", "sometimes", ""}}}).validate(); err == nil {
		t.Error("an unknown use was accepted")
	}
}

func TestMissingSheets(t *testing.T) {
	tp := &template{sheets: []*tSheet{{name: "☆Nguồn Value Help"}, {name: "☆Class"}}}
	got := tp.missingSheets("詳細はシート「使用API一覧」と「要件定義」シートを参照。xem sheet ☆Nguồn Value Help, sheet Class", map[string]bool{sheetKey("要件定義"): true, sheetKey("☆Class"): true})
	if strings.Join(got, ",") != "使用API一覧,☆Nguồn Value Help" {
		t.Errorf("missing %q", got)
	}
}
