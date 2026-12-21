package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCutWordsLongNames(t *testing.T) {
	name := "ZCL_DEMO_ORDER_QUERY~if_rap_query_provider~select"
	if got := cutWords(name, 40, 60); len(got) != 1 {
		t.Errorf("a name that fits the cell is cut: %q", got)
	}
	got := cutWords(name, 40, 40)
	if len(got) != 2 || strings.Join(got, "") != name || !strings.ContainsAny(got[0][len(got[0])-1:], "_~") {
		t.Errorf("a name too long is not cut behind a sign: %q", got)
	}
}

func TestColNumber(t *testing.T) {
	for _, n := range []int{1, 26, 27, 52, 703} {
		if got := colNumber(colName(n)); got != n {
			t.Errorf("%d: %s is read as %d", n, colName(n), got)
		}
	}
}

// frameStyles: 1 title; 2 a ruled cell; 3 the same at the right frame; 4 and 5
// these two in the last row, with the closing line.
const frameStyles = `<styleSheet><fonts><font/></fonts>
<fills><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFC0C0C0"/></patternFill></fill></fills>
<borders><border/><border><left style="thin"/><right style="thin"/><top style="thin"/><bottom style="thin"/></border>
<border><left style="thin"/><right style="medium"/><top style="thin"/><bottom style="thin"/></border>
<border><left style="thin"/><right style="thin"/><top style="thin"/><bottom style="medium"/></border>
<border><left style="thin"/><right style="medium"/><top style="thin"/><bottom style="medium"/></border></borders>
<cellXfs><xf/><xf fillId="1" borderId="1"/><xf borderId="1"/><xf borderId="2"/><xf borderId="3"/><xf borderId="4"/></cellXfs></styleSheet>`

// rowSheet writes cells given row by row, each row once.
func rowSheet(cells []tc) string {
	var b strings.Builder
	b.WriteString("<worksheet " + relNS + `><cols><col min="2" max="4" width="20"/></cols><sheetData>`)
	at := ""
	for _, c := range cells {
		if row := strings.TrimLeft(c.ref, "ABCD"); row != at {
			if at != "" {
				b.WriteString("</row>")
			}
			at = row
			fmt.Fprintf(&b, `<row r="%s">`, row)
		}
		fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t>%s</t></is></c>`, c.ref, c.style, c.text)
	}
	return b.String() + "</row></sheetData></worksheet>"
}

// Whatever the number of records: column A has a line between its rows, the
// frame is closed by the last row alone, and a ruled form keeps empty rows.
func TestWriteWorkbookFrame(t *testing.T) {
	for _, records := range []int{2, 1, 4, 20} {
		cells := []tc{{"A1", "機能名称", 0}, {"C1", "機能", 0}, {"A3", "行", 0}, {"B3", "No.", 1}, {"C3", "変更内容", 1}, {"D3", "担当", 1}}
		for r := 4; r <= 16; r++ {
			a, b := 2, 3
			if r == 16 {
				a, b = 4, 5
			}
			if r == 5 || r == 9 {
				b = 2 // the template left the frame open here
			}
			no, what, who := "", "", ""
			if r < 6 {
				no, what, who = fmt.Sprint(r-3), "変更", "担当者"
			}
			cells = append(cells, tc{fmt.Sprintf("A%d", r), fmt.Sprint(r - 3), 0}, tc{fmt.Sprintf("B%d", r), no, a},
				tc{fmt.Sprintf("C%d", r), what, a}, tc{fmt.Sprintf("D%d", r), who, b})
		}
		book := testBook(t, rowSheet(cells), map[string]string{
			"xl/styles.xml":              frameStyles,
			"[Content_Types].xml":        `<Types><Override PartName="/xl/worksheets/sheet1.xml" ContentType="x"/></Types>`,
			"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Type="http://x/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		})
		dir := t.TempDir()
		file, out := filepath.Join(dir, "t.xlsx"), filepath.Join(dir, "new.xlsx")
		text := "# 設計\n\n| row | No. | 変更内容 | 担当 |\n|---|---|---|---|\n"
		for i := 1; i <= records; i++ {
			text += fmt.Sprintf("| %d | %d | 新しい変更%d | 担当%d |\n", i, i, i, i)
		}
		texts := t.TempDir()
		for name, b := range map[string][]byte{file: book, filepath.Join(texts, "01_x.md"): []byte(text)} {
			if err := os.WriteFile(name, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := WriteWorkbook(file, texts, out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		tp, err := openTemplate(b)
		if err != nil {
			t.Fatal(err)
		}
		s := tp.sheets[0]
		if want := max(16, 3+records+3); s.last != want {
			t.Errorf("%d records: %d rows, want %d", records, s.last, want)
		}
		for r := 4; r <= s.last; r++ {
			if got := s.conv.at(r, 1).text; got != fmt.Sprint(r-3) {
				t.Errorf("%d records, row %d: number %q", records, r, got)
			}
			if got := tp.styles.sides(s.row(r).cells[4].style).R.Style; got != "medium" {
				t.Errorf("%d records, row %d: right side %q", records, r, got)
			}
			a, in := "hair", "thin"
			if r == s.last {
				a, in = "medium", "medium"
			}
			for c, want := range map[int]string{1: a, 2: in, 3: in, 4: in} {
				if got := tp.styles.sides(s.row(r).cells[c].style).B.Style; got != want {
					t.Errorf("%d records, row %d column %d: line below %q, want %q", records, r, c, got, want)
				}
			}
		}
	}
}
