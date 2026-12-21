package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTemplate makes a template of a graph paper sheet with a paragraph, a
// table and a flow, and the folder with its text.
func writeTemplate(t *testing.T) (file, dir, md string) {
	t.Helper()
	cells := []tc{{"A1", "機能名称", 0}, {"C1", "旧機能", 0}, {"A3", "行", 0}, {"B3", "1. 概要", 0},
		{"B4", "説明の文。", 0},
		{"B6", "No.", 1}, {"C6", "項目", 1}, {"D6", "備考", 1},
		{"B7", "1", 2}, {"C7", "品目", 2}, {"D7", "一行目を", 2}, {"B8", "", 3}, {"C8", "", 3}, {"D8", "続ける", 3},
		{"B9", "", 4}, {"C9", "", 4}, {"D9", "。", 4},
		{"B10", "2", 1}, {"C10", "数量", 1}, {"D10", "短い", 1},
	}
	for r := 4; r <= 40; r++ {
		cells = append(cells, tc{fmt.Sprintf("A%d", r), fmt.Sprint(r - 3), 0})
	}
	// cells of one row must stand together
	byRow := map[int][]tc{}
	for _, c := range cells {
		r, _, _ := cellRef(c.ref)
		byRow[r] = append(byRow[r], c)
	}
	var b strings.Builder
	b.WriteString(`<worksheet ` + relNS + `><cols><col min="2" max="4" width="20"/></cols><sheetData>`)
	for r := 0; r < 40; r++ {
		fmt.Fprintf(&b, `<row r="%d">`, r+1)
		for col := 0; col < 5; col++ {
			for _, c := range byRow[r] {
				if _, cc, _ := cellRef(c.ref); cc == col {
					fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t>%s</t></is></c>`, c.ref, c.style, c.text)
				}
			}
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData><headerFooter><oddFooter>&amp;LOld / 001&amp;R&amp;P</oddFooter></headerFooter><drawing r:id="rId1"/></worksheet>`)
	const u = 1000000
	anchor := func(r1, r2 int, in string) string {
		return fmt.Sprintf(`<xdr:twoCellAnchor><xdr:from><xdr:col>1</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:from><xdr:to><xdr:col>2</xdr:col><xdr:colOff>0</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>0</xdr:rowOff></xdr:to>%s<xdr:clientData/></xdr:twoCellAnchor>`, r1, r2, in)
	}
	drawing := `<xdr:wsDr xmlns:xdr="x" xmlns:a="a">` +
		anchor(14, 16, testShape(1, u, 3*u, u, u/3, "rect", "", "開始")) +
		anchor(20, 22, testShape(2, u, 4*u, u, u/3, "rect", "", "終了")) +
		anchor(16, 20, testArrow(`<a:stCxn id="1" idx="2"/><a:endCxn id="2" idx="0"/>`, 3*u/2, 33*u/10, 0, u/2)) + `</xdr:wsDr>`
	book := testBook(t, b.String(), map[string]string{
		"[Content_Types].xml":                 `<Types><Override PartName="/xl/worksheets/sheet1.xml" ContentType="x"/></Types>`,
		"xl/_rels/workbook.xml.rels":          `<Relationships><Relationship Id="rId1" Type="http://x/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/_rels/sheet1.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/relationships/drawing" Target="../drawings/drawing1.xml"/></Relationships>`,
		"xl/drawings/drawing1.xml":            drawing,
	})
	file, dir = filepath.Join(t.TempDir(), "template.xlsx"), t.TempDir()
	if err := os.WriteFile(file, book, 0o644); err != nil {
		t.Fatal(err)
	}
	return file, dir, convertBook(t, book).Text
}

func writeOut(t *testing.T, file, dir, text string) (string, WriteReport) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "01_x.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "new.xlsx")
	reps, err := WriteWorkbook(file, dir, out)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return convertBook(t, b).Text, reps[0]
}

func TestWriteWorkbookUnchanged(t *testing.T) {
	file, dir, md := writeTemplate(t)
	got, rep := writeOut(t, file, dir, md)
	if got != md {
		t.Errorf("the sheet changed:\n%s\nwas:\n%s", got, md)
	}
	if rep.Changed+rep.Added+rep.Removed+len(rep.Notes) != 0 {
		t.Errorf("report %+v", rep)
	}
}

func TestWriteWorkbookNewText(t *testing.T) {
	file, dir, md := writeTemplate(t)
	md = strings.Replace(md, "機能名称 = 旧機能", "機能名称 = 新機能", 1)
	md = strings.Replace(md, "# 設計", "# 新設計", 1)
	md = strings.Replace(md, "&LOld / 001&R&P", "&LNew / 002&R&P", 1)
	md = strings.Replace(md, "| 7 | 2 | 数量 | 短い |",
		"| 7 | 2 | ◆数量 | とても長い説明をここに書くと、列の幅に合わせて何行かに分けて表示される。<br>・二つ目 |\n| 4-6 | 3 | 単位 | A｜B |", 1)
	md = strings.Replace(md, "- [終了]\n", "- [終了]\n- [追加]\n", 1)
	md = strings.Replace(md, "- [開始] → [終了]\n", "- [開始] → [終了]\n- [終了] → (次へ) [追加]\n- [追加] → [開始]\n", 1)
	got, rep := writeOut(t, file, dir, md)
	wantAll(t, got, "# 新設計", "機能名称 = 新機能",
		"| 2 | ◆数量 | とても長い説明をここに書くと、列の幅に合わせて何行かに分けて表示される。<br>・二つ目 |",
		"| 3 | 単位 | A｜B |", "- [開始] → [終了]", "- [終了] → (次へ) [追加]", "- [追加] → [開始]", "Page footer: &LNew / 002&R&P", "## 1. 概要")
	if len(rep.Notes) != 0 || rep.Changed != 2 || rep.Added != 1 {
		t.Errorf("report %+v", rep)
	}
}

func TestWriteWorkbookRefuses(t *testing.T) {
	file, dir, md := writeTemplate(t)
	try := func(name, text, want string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(filepath.Join(dir, name))
		_, err := WriteWorkbook(file, dir, filepath.Join(t.TempDir(), "n.xlsx"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	try("01_x.md", md+"\nno place\n", "no [n] at the end")
	try("01_x.md", md+"\ntext [999]\n", "no such place")
	try("02_x.md", md, "no sheet 2")
	try("01_x.md", strings.Replace(md, "# 設計", "# a/b", 1), "does not take the sheet name")
	try("01_x.md", strings.Replace(md, "- [開始] → [終了]", "- [開始] → [無い]", 1), "not among the elements")
	try("01_x.md", strings.Replace(md, "| 7 | 2 | 数量 | 短い |", "| 7 | 2 | 数量 |", 1), "columns")
	if err := os.WriteFile(filepath.Join(dir, "01_x.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteWorkbook(file, dir, file); err == nil {
		t.Error("the template would have been overwritten")
	}
}

func TestCutLines(t *testing.T) {
	for _, c := range []struct {
		in    string
		width float64
		want  string
	}{
		{"あいうえお。かき", 10, "あいうえ/お。かき"}, // no line starts with 。
		{"使用する ZC_DEMO_PRODUCT です", 21, "使用する/ZC_DEMO_PRODUCT で/す"},
		{"abcdefghij", 4, "abcd/efgh/ij"},
		{"ABCDEFGHIJ", 4, "ABC/DEF/GHI/J"}, // capitals are wider
		{"一<br>二", 20, "一/二"},
	} {
		if got := strings.Join(cutLines(c.in, c.width), "/"); got != c.want {
			t.Errorf("%q: %s, want %s", c.in, got, c.want)
		}
	}
}
