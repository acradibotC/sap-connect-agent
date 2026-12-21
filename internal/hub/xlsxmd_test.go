package hub

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The styles of the made-up workbooks below, by index: 0 plain; 1 gray title
// with a full border; 2 top, left and right line; 3 left and right line;
// 4 left, right and bottom line; 5 as 2 in yellow; 6 struck out; 7 a date.
const testStyles = `<styleSheet><fonts><font/><font><strike/></font></fonts>
<fills><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFC0C0C0"/></patternFill></fill><fill><patternFill patternType="solid"><fgColor rgb="FFFFFF00"/></patternFill></fill></fills>
<borders><border/><border><left style="thin"/><right style="thin"/><top style="thin"/><bottom style="thin"/></border>
<border><left style="thin"/><right style="thin"/><top style="thin"/></border><border><left style="thin"/><right style="thin"/></border>
<border><left style="thin"/><right style="thin"/><bottom style="thin"/></border></borders>
<cellXfs><xf/><xf fillId="1" borderId="1"/><xf borderId="2"/><xf borderId="3"/><xf borderId="4"/><xf fillId="2" borderId="2"/><xf fontId="1"/><xf numFmtId="14"/></cellXfs></styleSheet>`

type tc struct {
	ref, text string
	style     int
}

func testSheet(cells []tc, more string) string {
	var b strings.Builder
	b.WriteString(`<worksheet ` + relNS + `><sheetData>`)
	for _, c := range cells {
		row := strings.TrimLeft(c.ref, "ABCDEFGHIJKLMNOPQRSTUVWXYZ")
		if c.style == 7 {
			fmt.Fprintf(&b, `<row r="%s"><c r="%s" s="7"><v>%s</v></c></row>`, row, c.ref, c.text)
			continue
		}
		fmt.Fprintf(&b, `<row r="%s"><c r="%s" s="%d" t="inlineStr"><is><t>%s</t></is></c></row>`, row, c.ref, c.style, c.text)
	}
	return b.String() + `</sheetData>` + more + `</worksheet>`
}

func testBook(t *testing.T, sheet string, more map[string]string) []byte {
	t.Helper()
	parts := map[string]string{
		"xl/workbook.xml":            `<workbook ` + relNS + `><sheets><sheet name="設計" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/styles.xml":              testStyles,
		"xl/worksheets/sheet1.xml":   sheet,
	}
	for k, v := range more {
		parts[k] = v
	}
	return officeZip(t, parts)
}

func convertBook(t *testing.T, b []byte) SheetDoc {
	t.Helper()
	docs, err := XLSXMarkdown(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return docs[0]
}

func wantAll(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in:\n%s", w, text)
		}
	}
}

// A graph paper sheet: line numbers in column A, a table made of borders,
// sentences and names cut over rows.
func TestXLSXMarkdownGraphPaper(t *testing.T) {
	cells := []tc{
		{"A1", "プロジェクト名", 0}, {"C1", "DEMO", 0},
		{"A3", "行", 0}, {"B3", "1. 出力項目", 0},
		{"A4", "1", 0}, {"B4", "※ 必須項目は保存時に", 0},
		{"A5", "2", 0}, {"B5", "チェックする。", 0},
		{"A6", "3", 0}, {"B6", "No.", 1}, {"C6", "項目", 1}, {"D6", "CDS ID", 1}, {"E6", "備考", 1},
		{"A7", "4", 0}, {"B7", "1", 2}, {"C7", "品目", 5}, {"D7", "ZC_DEMO_", 2}, {"E7", "・検索ヘルプを", 2},
		{"A8", "5", 0}, {"B8", "", 3}, {"C8", "", 3}, {"D8", "01", 3}, {"E8", "使用する。", 3},
		{"A9", "6", 0}, {"B9", "", 4}, {"C9", "", 4}, {"D9", "", 4}, {"E9", "・【必須】", 4},
		{"A10", "7", 0}, {"B10", "2", 2}, {"C10", "数量", 2}, {"D10", "ZC_DEMO", 2}, {"E10", "Name of the", 2},
		{"A11", "8", 0}, {"B11", "", 4}, {"C11", "", 4}, {"D11", "", 4}, {"E11", "field", 4},
		{"A12", "9", 0}, {"B12", "4", 2}, {"C12", "単位", 2}, {"D12", "ZC_DEMO", 2}, {"E12", "abc_def", 2},
		{"A13", "10", 0}, {"B13", "", 4}, {"C13", "", 4}, {"D13", "", 4}, {"E13", "ghi_jkl", 4},
	}
	d := convertBook(t, testBook(t, testSheet(cells, ""), nil))
	wantAll(t, d.Text,
		"Excel row = n + 3.", "プロジェクト名 = DEMO", "## 1. 出力項目 [0]",
		"※ 必須項目は保存時にチェックする。 [1-2]",
		"| row | No. | 項目 | CDS ID | 備考 |",
		"| 4-6 | 1 | ◆品目 | ZC_DEMO_01 | ・検索ヘルプを使用する。<br>・【必須】 |",
		"| 7-8 | 2 | 数量 | ZC_DEMO | Name of the field |")
	issues := strings.Join(d.Issues, "\n")
	wantAll(t, issues, "No. jumps from 2 to 4", "a name may have been cut in two: abc_def ghi_jkl")
	if strings.Contains(issues, "missing") || !d.NeedsPicture() {
		t.Errorf("issues %q", issues)
	}
}

// The No. column of a plain list in column A is data, not line numbers.
func TestXLSXMarkdownKeepsAListNumber(t *testing.T) {
	cells := []tc{{"A1", "No.", 1}, {"B1", "Name", 1}, {"C1", "Text", 1}}
	for i := 1; i <= 12; i++ {
		cells = append(cells, tc{fmt.Sprintf("A%d", i+1), fmt.Sprint(i), 1}, tc{fmt.Sprintf("B%d", i+1), fmt.Sprintf("n%d", i), 1}, tc{fmt.Sprintf("C%d", i+1), "x", 1})
	}
	d := convertBook(t, testBook(t, testSheet(cells, ""), nil))
	wantAll(t, d.Text, "[n] is the Excel row", "| row | No. | Name | Text |", "| 13 | 12 | n12 | x |")
	if len(d.Issues) != 0 || d.NeedsPicture() {
		t.Errorf("issues %v", d.Issues)
	}
}

func TestXLSXMarkdownMergesStrikeAndDates(t *testing.T) {
	cells := []tc{
		{"A1", "区分", 1}, {"B1", "項目", 1}, {"C1", "日付", 1},
		{"A2", "共通", 1}, {"B2", "a", 1}, {"C2", "x", 1},
		{"A3", "", 1}, {"B3", "b", 1}, {"C3", "y", 1},
		{"A5", "旧仕様", 6}, {"A7", "45000", 7},
	}
	d := convertBook(t, testBook(t, testSheet(cells, `<mergeCells><mergeCell ref="A2:A3"/></mergeCells>`), nil))
	wantAll(t, d.Text, "| 2 | 共通 | a | x |", "| 3 | 共通 | b | y |", "~~旧仕様~~", "2023-03-15")
	if len(d.Issues) != 0 {
		t.Errorf("issues %v", d.Issues)
	}
}

func testShape(id, x, y, w, h int, geom, fill, text string) string {
	f := ""
	if fill != "" {
		f = `<a:solidFill><a:srgbClr val="` + fill + `"/></a:solidFill>`
	}
	return fmt.Sprintf(`<xdr:sp><xdr:nvSpPr><xdr:cNvPr id="%d"/></xdr:nvSpPr><xdr:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="%s"/>%s</xdr:spPr><xdr:txBody><a:p><a:r><a:t>%s</a:t></a:r></a:p></xdr:txBody></xdr:sp>`,
		id, x, y, w, h, geom, f, text)
}

func testArrow(ends string, x, y, w, h int) string {
	return fmt.Sprintf(`<xdr:cxnSp><xdr:nvCxnSpPr><xdr:cNvPr id="99"/><xdr:cNvCxnSpPr>%s</xdr:cNvCxnSpPr></xdr:nvCxnSpPr><xdr:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="straightConnector1"/><a:ln><a:tailEnd type="triangle"/></a:ln></xdr:spPr></xdr:cxnSp>`, ends, x, y, w, h)
}

func testDrawing(anchors ...[3]any) string {
	var b strings.Builder
	b.WriteString(`<xdr:wsDr xmlns:xdr="x" xmlns:a="a">`)
	for _, a := range anchors {
		fmt.Fprintf(&b, `<xdr:twoCellAnchor><xdr:from><xdr:col>1</xdr:col><xdr:row>%d</xdr:row></xdr:from><xdr:to><xdr:col>5</xdr:col><xdr:row>%d</xdr:row></xdr:to>%s</xdr:twoCellAnchor>`, a[0], a[1], a[2])
	}
	return b.String() + `</xdr:wsDr>`
}

func bookWithDrawing(t *testing.T, drawing string) []byte {
	return testBook(t, testSheet([]tc{{"A1", "Flow", 0}}, `<drawing r:id="rId1"/>`), map[string]string{
		"xl/worksheets/_rels/sheet1.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/relationships/drawing" Target="../drawings/drawing1.xml"/></Relationships>`,
		"xl/drawings/drawing1.xml":            drawing,
		"xl/drawings/_rels/drawing1.xml.rels": `<Relationships><Relationship Id="rId7" Type="http://x/relationships/image" Target="../media/image1.png"/></Relationships>`,
		"xl/media/image1.png":                 "PNG",
	})
}

func TestXLSXMarkdownFlow(t *testing.T) {
	const u = 1000000
	d := convertBook(t, bookWithDrawing(t, testDrawing(
		[3]any{2, 3, testShape(1, 0, 0, 2*u, u/2, "rect", "", "作成者")},
		[3]any{2, 3, testShape(2, 2*u, 0, 2*u, u/2, "rect", "", "承認者")},
		[3]any{2, 3, testShape(3, 4*u, 0, 2*u, u/2, "rect", "", "システム")},
		[3]any{5, 6, testShape(10, u/2, u, u, u/2, "rect", "", "1 入力")},
		[3]any{9, 12, testShape(11, 5*u/2, 3*u, u, u/2, "diamond", "FFFF00", "2 判定")},
		[3]any{20, 22, testShape(12, 9*u/2, 3*u, u, u/2, "rect", "", "3 登録")},
		[3]any{10, 10, testShape(13, 15*u/4, 3*u, u/2, u/4, "rect", "", "OK")},
		[3]any{6, 9, testArrow(`<a:stCxn id="10" idx="2"/><a:endCxn id="11" idx="0"/>`, 0, 0, 0, 0)},
		[3]any{10, 10, testArrow(`<a:stCxn id="11" idx="3"/><a:endCxn id="12" idx="1"/>`, 0, 0, 0, 0)},
	)))
	wantAll(t, d.Text, "### Drawing [3-23]", "Columns (lanes): 作成者 | 承認者 | システム",
		"- [1 入力] (column: 作成者)", "- ◆[2 判定] (column: 承認者) {decision}",
		"- [1 入力] → [2 判定]", "- [2 判定] → (OK) [3 登録]")
	if d.Diagrams != 1 || !d.NeedsPicture() || len(d.Issues) != 0 {
		t.Errorf("diagrams %d, issues %v", d.Diagrams, d.Issues)
	}
}

// Arrows that are not attached: the ends come from the nearest shapes, and
// one that ends nowhere is reported. Shapes in a group are found too.
func TestXLSXMarkdownLooseArrowsAndGroups(t *testing.T) {
	const u = 1000000
	group := `<xdr:grpSp><xdr:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="2000000" cy="2000000"/><a:chOff x="0" y="0"/><a:chExt cx="1000000" cy="1000000"/></a:xfrm></xdr:grpSpPr>` +
		testShape(1, 0, 0, u/2, u/4, "rect", "", "甲") + `</xdr:grpSp>`
	d := convertBook(t, bookWithDrawing(t, testDrawing(
		[3]any{2, 8, group},
		[3]any{2, 4, testShape(2, 3*u, 0, u, u/2, "rect", "", "乙")},
		[3]any{3, 3, testArrow("", u, u/4, 2*u, 0)},
		[3]any{30, 40, testArrow("", 9*u, 9*u, u, u)},
		[3]any{50, 60, `<xdr:graphicFrame/>`},
	)))
	wantAll(t, d.Text, "- [甲] → {ends guessed} [乙]")
	wantAll(t, strings.Join(d.Issues, "\n"), "1 line(s) or arrow(s) are not attached", "1 arrow(s) are not attached: their ends", "1 chart(s) or SmartArt")
}

func TestWorkbookTextIsWrittenAndRemoved(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, ".sap", "inbox")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(in, "a.xlsx")
	b := bookWithDrawing(t, testDrawing([3]any{1, 2, `<xdr:pic><xdr:nvPicPr><xdr:cNvPr id="1"/></xdr:nvPicPr><xdr:blipFill><a:blip xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:embed="rId7"/></xdr:blipFill></xdr:pic>`}))
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	docs, err := writeWorkbookText(file)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(file+sheetsSuffix, "01_設計-pic1.png")); string(b) != "PNG" || !strings.Contains(docs[0].Text, "file 01_設計-pic1.png") {
		t.Errorf("the picture is not there: %q in %s", b, docs[0].Text)
	}
	if got := doubtfulSheets(docs); len(got) != 1 || got[0] != "設計" {
		t.Errorf("doubtful %v", got)
	}
	list, _ := os.ReadFile(file + ".txt")
	wantAll(t, string(list), "a.xlsx.sheets/", "| 1 | 設計 | 01_設計.md |", "1 picture(s): look at their files")

	// The check adds its findings to the sheet and the list; a second
	// conversion starts from a clean sheet.
	r, err := parseCheck("Here:\n```json\n" + `{"differences":[{"rows":"3","markdown":"○","picture":"×","sure":false}],"screens":[{"rows":5,"text":"List"}]}` + "\n```")
	if err != nil {
		t.Fatal(err)
	}
	md := filepath.Join(file+sheetsSuffix, "01_設計.md")
	if err := appendFile(md, r.markdown("sonnet", [2]int{1, 1})); err != nil {
		t.Fatal(err)
	}
	if err := writeWorkbookList(file, docs, map[int]int{1: 1}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(md)
	wantAll(t, string(text), "- [3] (not sure) text: ○ / picture: ×", "- [5] List")
	list, _ = os.ReadFile(file + ".txt")
	wantAll(t, string(list), "compared with pictures: 1 difference(s)")
	if _, err := writeWorkbookText(file); err != nil {
		t.Fatal(err)
	}
	if text, _ = os.ReadFile(md); strings.Contains(string(text), "Compared with") {
		t.Error("the old findings are still there")
	}

	// A file that is not ours stays, and keeps the folder.
	mine := filepath.Join(file+sheetsSuffix, "mine.docx")
	if err := os.WriteFile(mine, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := deleteInboxFile(dir, ".sap/inbox/a.xlsx"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("a file of the user was deleted")
	}
	if _, err := os.Stat(md); err == nil {
		t.Error("the sheet text is still there")
	}
}

func TestParseCheckRefusesOtherAnswers(t *testing.T) {
	for _, s := range []string{"", "no idea", "{not json}"} {
		if _, err := parseCheck(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

func TestReadWorkbookIsConvertedOnce(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	t.Setenv("TMPDIR", tmp)
	file := filepath.Join(t.TempDir(), "a.xlsx")
	if err := os.WriteFile(file, testBook(t, testSheet([]tc{{"A1", "x", 0}}, ""), nil), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := ReadWorkbook(t.Context(), file, "v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	dirs, _ := filepath.Glob(filepath.Join(tmp, "vsp-excel", "*"))
	if len(dirs) != 1 || !strings.Contains(list, dirs[0]) {
		t.Fatalf("folders %v, list %s", dirs, list)
	}
	if err := os.WriteFile(filepath.Join(dirs[0], "list.txt"), []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again, _ := ReadWorkbook(t.Context(), file, "v1", nil); again != "kept" {
		t.Error("the same workbook was converted again")
	}
	if again, _ := ReadWorkbook(t.Context(), file, "v2", nil); again == "kept" {
		t.Error("a new version did not convert again")
	}
	if items, _ := os.ReadDir(filepath.Dir(file)); len(items) != 1 {
		t.Error("something was written beside the workbook")
	}
	if _, err := ReadWorkbook(t.Context(), file, "v1", []int{9}); err == nil {
		t.Error("a sheet that does not exist was accepted")
	}
	if _, err := ReadWorkbook(t.Context(), "a.xls", "v1", nil); err == nil {
		t.Error("an old .xls was accepted")
	}
}
