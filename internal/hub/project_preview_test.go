package hub

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

func officeZip(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range parts {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const relNS = `xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

func TestXLSXSheetsGridDatesAndMerges(t *testing.T) {
	b := officeZip(t, map[string]string{
		"xl/workbook.xml": `<workbook ` + relNS + `><sheets><sheet name="設計" r:id="rId1"/><sheet name="Old" state="hidden" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Target="/xl/worksheets/sheet2.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst><si><t>項目</t></si><si><r><t>A</t></r><r><t>B</t></r><rPh><t>ルビ</t></rPh></si></sst>`,
		"xl/styles.xml": `<styleSheet><numFmts><numFmt numFmtId="200" formatCode="yyyy&quot;年&quot;m&quot;月&quot;d&quot;日&quot;"/>` +
			`<numFmt numFmtId="201" formatCode="0.00E+00"/></numFmts>` +
			`<cellXfs><xf numFmtId="0"/><xf numFmtId="200"/><xf numFmtId="201"/><xf numFmtId="20"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="s"><v>1</v></c></row>` +
			`<row r="3"><c r="B3" s="1"><v>45000</v></c><c r="C3" s="2"><v>1234</v></c><c r="D3" s="3"><v>0.5</v></c><c r="E3" t="b"><v>1</v></c></row>` +
			`</sheetData><mergeCells><mergeCell ref="A1:B2"/><mergeCell ref="Z1:Z9"/></mergeCells></worksheet>`,
		"xl/worksheets/sheet2.xml": `<worksheet><sheetData><row><c t="inlineStr"><is><t>x</t></is></c></row></sheetData></worksheet>`,
	})
	sheets, err := XLSXSheets(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(sheets) != 2 || sheets[0].Name != "設計" || sheets[0].Hidden || !sheets[1].Hidden {
		t.Fatalf("sheets %+v", sheets)
	}
	g := sheets[0]
	want := [][]string{
		{"項目", "", "AB", "", ""},
		{"", "", "", "", ""},
		{"", "2023-03-15", "1234", "12:00:00", "TRUE"},
	}
	if len(g.Rows) != 3 {
		t.Fatalf("rows %q", g.Rows)
	}
	for i := range want {
		if strings.Join(g.Rows[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("row %d = %q, want %q", i, g.Rows[i], want[i])
		}
	}
	if len(g.Merges) != 1 || g.Merges[0] != (mergeArea{Row: 0, Col: 0, RowSpan: 2, ColSpan: 2}) {
		t.Errorf("merges %+v (the one past the data is dropped)", g.Merges)
	}
	if sheets[1].Rows[0][0] != "x" {
		t.Errorf("inline string: %q", sheets[1].Rows)
	}
}

func TestCellRef(t *testing.T) {
	for ref, want := range map[string][2]int{"A1": {0, 0}, "Z10": {9, 25}, "AA1": {0, 26}, "XFD3": {2, 16383}} {
		r, c, ok := cellRef(ref)
		if !ok || r != want[0] || c != want[1] {
			t.Errorf("%s = %d,%d,%v", ref, r, c, ok)
		}
	}
	for _, bad := range []string{"", "1", "A", "A0", "ABCD1"} {
		if _, _, ok := cellRef(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDOCXMarkdown(t *testing.T) {
	p := func(style, text string) string {
		s := ""
		if style != "" {
			s = `<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`
		}
		return `<w:p>` + s + `<w:r><w:t>` + text + `</w:t></w:r></w:p>`
	}
	doc := `<w:document xmlns:w="w"><w:body>` + p("Title", "基本設計書") + p("1", "概要") + p("", "本文") +
		`<w:p><w:pPr><w:numPr/></w:pPr><w:r><w:t>項目一</w:t></w:r></w:p>` +
		`<w:tbl><w:tr><w:tc>` + p("", "No") + `</w:tc><w:tc>` + p("", "名|称") + `</w:tc></w:tr>` +
		`<w:tr><w:tc>` + p("", "1") + `</w:tc><w:tc>` + p("", "a") + p("", "b") + `</w:tc></w:tr></w:tbl>` +
		p("Heading2", "詳細") + `</w:body></w:document>`
	b := officeZip(t, map[string]string{"word/document.xml": doc})
	md, err := DOCXMarkdown(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# 基本設計書\n", "# 概要\n", "本文\n", "- 項目一\n", "| No | 名\\|称 |\n| --- | --- |\n| 1 | a b |\n", "## 詳細\n"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestPPTXMarkdownInSlideOrder(t *testing.T) {
	slide := func(s string) string { return `<p:sld><a:p><a:r><a:t>` + s + `</a:t></a:r></a:p></p:sld>` }
	b := officeZip(t, map[string]string{"ppt/slides/slide10.xml": slide("ten"), "ppt/slides/slide2.xml": slide("two")})
	md, err := PPTXMarkdown(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "## Slide 2\n\n- two") || strings.Index(md, "two") > strings.Index(md, "ten") {
		t.Fatalf("got\n%s", md)
	}
}

func TestReadProjectFileKinds(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sjis, _ := japanese.ShiftJIS.NewEncoder().Bytes([]byte("名前,値\n設計,\"1,5\"\n"))
	write("a.csv", sjis)
	write("b.png", []byte("\x89PNG\r\n\x1a\n"))
	write("c.pdf", []byte("%PDF-1.4"))
	write("d.xls", []byte{0xD0, 0xCF})
	write("e.docx", []byte("not a zip"))
	write("f.abap", []byte("REPORT z.\n"))
	write("g.bin", []byte{0, 1, 2})

	for name, want := range map[string]string{"a.csv": "sheet", "b.png": "image", "c.pdf": "pdf", "d.xls": "binary", "e.docx": "binary", "f.abap": "text", "g.bin": "binary"} {
		p, err := readProjectFile(dir, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Kind != want {
			t.Errorf("%s: kind %q, want %q", name, p.Kind, want)
		}
	}
	p, _ := readProjectFile(dir, "a.csv")
	if strings.Join(p.Sheets[0].Rows[1], "|") != "設計|1,5" {
		t.Errorf("Shift_JIS CSV: %q", p.Sheets[0].Rows)
	}
	p, _ = readProjectFile(dir, "b.png")
	if !strings.HasPrefix(p.DataURL, "data:image/png;base64,") {
		t.Errorf("image: %q", p.DataURL)
	}
	if p, _ = readProjectFile(dir, "d.xls"); p.Note != noteOldOffice {
		t.Errorf("xls note %q", p.Note)
	}
	if p, _ = readProjectFile(dir, "e.docx"); p.Note != noteUnreadable || p.Text == "" {
		t.Errorf("broken docx: %+v", p)
	}
}

func TestXLSXWithBackslashPartNames(t *testing.T) {
	b := officeZip(t, map[string]string{
		`xl\workbook.xml`:            `<workbook ` + relNS + `><sheets><sheet name="S" r:id="rId1"/></sheets></workbook>`,
		`xl\_rels\workbook.xml.rels`: `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		`xl\worksheets\sheet1.xml`:   `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>ok</t></is></c></row></sheetData></worksheet>`,
	})
	sheets, err := XLSXSheets(bytes.NewReader(b), int64(len(b)))
	if err != nil || sheets[0].Rows[0][0] != "ok" {
		t.Fatalf("%v %+v", err, sheets)
	}
}

func TestDeleteInboxFile(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, ".sap", "inbox")
	if err := os.MkdirAll(filepath.Join(in, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.xlsx", "a.xlsx.txt", "b.md"} {
		os.WriteFile(filepath.Join(in, n), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(dir, ".sap", "naming.yaml"), []byte("x"), 0o644)

	got, err := deleteInboxFile(dir, ".sap/inbox/a.xlsx")
	if err != nil || strings.Join(got, ",") != ".sap/inbox/a.xlsx,.sap/inbox/a.xlsx.txt" {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(in, "b.md")); err != nil {
		t.Fatal("another file went too")
	}
	for _, bad := range []string{".sap/naming.yaml", ".sap/inbox/sub", ".sap/inbox/../naming.yaml", ".sap/inbox/", "b.md", ".sap/inbox/sub/x", "../.sap/inbox/b.md"} {
		if _, err := deleteInboxFile(dir, bad); err == nil {
			t.Errorf("%q was deleted", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".sap", "naming.yaml")); err != nil {
		t.Fatal("naming.yaml is gone")
	}
}
