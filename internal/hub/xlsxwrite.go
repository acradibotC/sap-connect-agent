package hub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// WriteWorkbook is the way back from XLSXMarkdown: it makes a workbook from a
// template and the text of its sheets. Whoever writes the text changes, adds
// or removes paragraphs, records and flows in the notation the reader uses,
// and leaves the place [n] of a block (or gives that of a similar one) to say
// what it should look like. What did not change is copied cell by cell;
// what did is laid out again: lines cut to the width of the column, borders
// round the record, yellow where ◆ says so, the flow drawn from its elements.
// The result is read again and compared with the text.

// xBlock is a piece of a sheet as it was written, with its Excel rows.
type xBlock struct {
	kind  rune // p paragraph, t table, d drawing
	a, b  int
	col   int
	text  string
	bands []xBand
	head  []string
	headA int // 0: the table has no title row
	headB int
	recs  []xRecord
	dg    *diagram
}

func (b xBlock) ownsRows() bool { return b.kind != 'd' || len(b.dg.edges) > 0 }

// WriteReport says what became of each sheet.
type WriteReport struct {
	Sheet                string
	Kept, Changed, Added int // blocks and records
	Removed              int
	Rows                 int
	Notes                []string
}

// --- the template ----------------------------------------------------------------

type tCell struct {
	style int
	raw   string // everything inside <c>, with its type, for a copy
	typ   string
	text  bool
	f     string // a formula of its own, not one shared with other cells
	calc  bool
}

type tRow struct {
	attrs string // ht, customHeight, hidden ... as they are
	ht    float64
	cells map[int]tCell
}

type tSheet struct {
	name, part   string
	xml          string
	from, to     int // <sheetData> in xml
	rows         map[int]*tRow
	last         int
	conv         *sheetConv
	widths       map[int]float64
	defW, defH   float64
	drawing      string // part name
	drawXML      string
	anchors      [][2]int // byte ranges in drawXML
	pxPerWidth   float64  // EMU per width unit
	diagrams     []*diagram
	unitsPerWide float64
}

type template struct {
	z      *zipDecoder
	sheets []*tSheet
	styles *styleBook
	sst    []xRich
}

func (d *zipDecoder) raw(name string) (string, error) {
	rc, err := d.open(name)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	return string(b), err
}

func openTemplate(data []byte) (*template, error) {
	z, err := openOfficeZip(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	t := &template{z: z}
	var wb struct {
		Pr struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := z.decode("xl/workbook.xml", &wb); err != nil {
		return nil, err
	}
	var sst struct {
		SI []xRich `xml:"si"`
	}
	if z.files["xl/sharedStrings.xml"] != nil {
		if err := z.decode("xl/sharedStrings.xml", &sst); err != nil {
			return nil, err
		}
	}
	t.sst = sst.SI
	sx, err := z.raw("xl/styles.xml")
	if err != nil {
		return nil, err
	}
	var st xStyles
	if err := z.decode("xl/styles.xml", &st); err != nil {
		return nil, err
	}
	if t.styles, err = newStyleBook(sx, st); err != nil {
		return nil, err
	}
	dates := xlsxDateStyles(z)
	target := z.rels("xl/workbook.xml")
	for i, w := range wb.Sheets {
		s := &tSheet{name: w.Name, part: target[w.RID]}
		t.sheets = append(t.sheets, s)
		conv := &sheetConv{g: map[[2]int]*xCell{}, used: map[[2]int]bool{}}
		if conv.read(z, s.part, sst.SI, st, dates, wb.Pr.Date1904 == "1" || wb.Pr.Date1904 == "true") != nil {
			continue
		}
		s.drawing = z.rels(s.part)["type:drawing"]
		if s.drawing != "" {
			s.diagrams, _, _ = readDrawing(z, s.drawing)
			takePictures(z, s.diagrams, sheetBase(SheetDoc{Index: i + 1, Name: w.Name}))
			if s.drawXML, err = z.raw(s.drawing); err != nil {
				return nil, err
			}
			s.anchors = anchorRanges(s.drawXML)
		}
		conv.convert(w.Name, s.diagrams)
		s.conv = conv
		if err := s.load(z); err != nil {
			return nil, fmt.Errorf("sheet %s: %w", w.Name, err)
		}
	}
	return t, nil
}

var reDefaults = regexp.MustCompile(`<sheetFormatPr[^>]*>`)

func xmlAttr(tag, name string) string {
	m := regexp.MustCompile(`\s` + name + `="([^"]*)"`).FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}

func atof(s string, or float64) float64 {
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return or
}

// load keeps the rows of the sheet as they are written, for copying.
func (s *tSheet) load(z *zipDecoder) error {
	x, err := z.raw(s.part)
	if err != nil {
		return err
	}
	s.xml = x
	s.from = strings.Index(x, "<sheetData")
	if s.from < 0 {
		return errors.New("no cells")
	}
	if end := strings.Index(x[s.from:], "</sheetData>"); end >= 0 {
		s.to = s.from + end + len("</sheetData>")
	} else {
		s.to = s.from + strings.Index(x[s.from:], ">") + 1
	}
	def := reDefaults.FindString(x)
	s.defW, s.defH = atof(xmlAttr(def, "defaultColWidth"), 8.43), atof(xmlAttr(def, "defaultRowHeight"), 13.5)
	s.widths = map[int]float64{}
	if a := strings.Index(x, "<cols>"); a >= 0 {
		b := strings.Index(x, "</cols>")
		for _, c := range regexp.MustCompile(`<col [^>]*>`).FindAllString(x[a:b], -1) {
			lo, hi := int(atof(xmlAttr(c, "min"), 0)), int(atof(xmlAttr(c, "max"), 0))
			for i := lo; i <= min(hi, 400); i++ {
				s.widths[i] = atof(xmlAttr(c, "width"), s.defW)
			}
		}
	}
	var sh struct {
		Rows []struct {
			R     int        `xml:"r,attr"`
			Attrs []xml.Attr `xml:",any,attr"`
			C     []struct {
				Ref string `xml:"r,attr"`
				T   string `xml:"t,attr"`
				S   int    `xml:"s,attr"`
				F   *struct {
					T string `xml:"t,attr"`
					X string `xml:",chardata"`
				} `xml:"f"`
				V  *string `xml:"v"`
				IS *struct {
					X string `xml:",innerxml"`
				} `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal([]byte(x), &sh); err != nil {
		return err
	}
	s.rows = map[int]*tRow{}
	row := 0
	for _, r := range sh.Rows {
		row++
		if r.R > 0 {
			row = r.R
		}
		tr := &tRow{ht: s.defH, cells: map[int]tCell{}}
		for _, a := range r.Attrs {
			switch a.Name.Local {
			case "ht":
				tr.ht = atof(a.Value, s.defH)
				fallthrough
			case "customHeight", "hidden", "s", "customFormat", "thickTop", "thickBot", "outlineLevel", "collapsed":
				if a.Name.Space == "" {
					tr.attrs += fmt.Sprintf(` %s="%s"`, a.Name.Local, html.EscapeString(a.Value))
				}
			}
		}
		col := 0
		for _, c := range r.C {
			col++
			if _, cc, ok := cellRef(c.Ref); ok {
				col = cc + 1
			}
			tc := tCell{style: c.S, typ: c.T, calc: c.F != nil}
			if c.F != nil && c.F.T == "" {
				tc.f = "<f>" + escapeText(c.F.X) + "</f>"
			}
			switch {
			case c.IS != nil:
				tc.raw = "<is>" + c.IS.X + "</is>"
			case c.V != nil:
				tc.raw = "<v>" + html.EscapeString(*c.V) + "</v>"
			}
			tc.text = s.conv.at(row, col).text != ""
			tr.cells[col] = tc
		}
		s.rows[row] = tr
		s.last = max(s.last, row)
	}
	s.last = max(s.last, s.conv.maxR)
	s.pxPerWidth = s.scale()
	s.unitsPerWide = 1.25
	return nil
}

func (s *tSheet) row(r int) *tRow {
	if x := s.rows[r]; x != nil {
		return x
	}
	return &tRow{ht: s.defH, cells: map[int]tCell{}}
}

func (s *tSheet) width(c int) float64 {
	if w, ok := s.widths[c]; ok {
		return w
	}
	return s.defW
}

func (s *tSheet) span(a, b int) float64 {
	w := 0.0
	for c := a; c <= b; c++ {
		w += s.width(c)
	}
	return w
}

// --- styles ----------------------------------------------------------------------

type sideXML struct {
	Style string `xml:"style,attr"`
	In    string `xml:",innerxml"`
}

func (s sideXML) xml(name string) string {
	if s.Style == "" {
		return "<" + name + "/>"
	}
	return "<" + name + ` style="` + s.Style + `">` + s.In + "</" + name + ">"
}

type borderXML struct {
	L sideXML `xml:"left"`
	R sideXML `xml:"right"`
	T sideXML `xml:"top"`
	B sideXML `xml:"bottom"`
}

// styleBook adds cell formats to those of the template.
type styleBook struct {
	xml       string
	xfs       []string
	fillOf    []int
	borderOf  []int
	borders   []borderXML
	yellow    map[int]bool // fills
	yellowID  int
	fills     int
	newFill   string
	seenXF    map[string]int
	seenB     map[borderXML]int
	oldXF     int
	oldBorder int
}

func section(x, name string) (int, int, error) {
	a := strings.Index(x, "<"+name+" ")
	if a < 0 {
		a = strings.Index(x, "<"+name+">")
	}
	b := strings.Index(x, "</"+name+">")
	if a < 0 || b < a {
		return 0, 0, fmt.Errorf("the styles of the template have no %s", name)
	}
	return a, b, nil
}

func newStyleBook(x string, st xStyles) (*styleBook, error) {
	b := &styleBook{xml: x, yellow: map[int]bool{}, yellowID: -1, fills: len(st.Fills), seenXF: map[string]int{}, seenB: map[borderXML]int{}}
	i, j, err := section(x, "cellXfs")
	if err != nil {
		return nil, err
	}
	b.xfs = regexp.MustCompile(`(?s)<xf(?: [^>]*)?/>|<xf(?: [^>]*[^/])?>.*?</xf>`).FindAllString(x[i:j], -1)
	var all struct {
		B []borderXML `xml:"borders>border"`
	}
	if err := xml.Unmarshal([]byte(x), &all); err != nil {
		return nil, err
	}
	b.borders = all.B
	if len(b.xfs) != len(st.XF) || len(b.borders) != len(st.Borders) {
		return nil, errors.New("the styles of the template could not be read")
	}
	for _, xf := range st.XF {
		b.fillOf, b.borderOf = append(b.fillOf, xf.Fill), append(b.borderOf, xf.Border)
	}
	for k, f := range st.Fills {
		if f.P.Type == "solid" && strings.HasSuffix(strings.ToUpper(f.P.FG.RGB), "FFFF00") {
			b.yellow[k] = true
			if b.yellowID < 0 {
				b.yellowID = k
			}
		}
	}
	for k, v := range b.xfs {
		if _, ok := b.seenXF[v]; !ok {
			b.seenXF[v] = k
		}
	}
	for k, v := range b.borders {
		if _, ok := b.seenB[v]; !ok {
			b.seenB[v] = k
		}
	}
	b.oldXF, b.oldBorder = len(b.xfs), len(b.borders)
	return b, nil
}

func setAttr(tag, name, val string) string {
	end := strings.IndexByte(tag, '>')
	head, rest := tag[:end], tag[end:]
	re := regexp.MustCompile(`\s` + name + `="[^"]*"`)
	if re.MatchString(head) {
		return re.ReplaceAllString(head, " "+name+`="`+val+`"`) + rest
	}
	if strings.HasSuffix(head, "/") {
		return head[:len(head)-1] + " " + name + `="` + val + `"/` + rest
	}
	return head + " " + name + `="` + val + `"` + rest
}

// change is how a copied format differs: the lines above and below, the
// yellow. A nil line stays as it is.
type change struct {
	top, bottom *sideXML
	left, right *sideXML
	yellow      int // 0 as it is, 1 yellow, -1 not yellow
	under       int // the fill to show instead of the yellow
}

func (b *styleBook) with(style int, c change) int {
	if style < 0 || style >= len(b.xfs) {
		return style
	}
	bo, fill := b.borders[b.borderOf[style]], b.fillOf[style]
	if c.top != nil {
		bo.T = *c.top
	}
	if c.bottom != nil {
		bo.B = *c.bottom
	}
	if c.left != nil {
		bo.L = *c.left
	}
	if c.right != nil {
		bo.R = *c.right
	}
	switch {
	case c.yellow > 0 && !b.yellow[fill]:
		if b.yellowID < 0 {
			b.newFill = `<fill><patternFill patternType="solid"><fgColor rgb="FFFFFF00"/><bgColor indexed="64"/></patternFill></fill>`
			b.yellowID = b.fills
			b.yellow[b.yellowID] = true
		}
		fill = b.yellowID
	case c.yellow < 0 && b.yellow[fill]:
		fill = c.under
	}
	bid, ok := b.seenB[bo]
	if !ok {
		bid = len(b.borders)
		b.borders = append(b.borders, bo)
		b.seenB[bo] = bid
	}
	if bid == b.borderOf[style] && fill == b.fillOf[style] {
		return style
	}
	x := setAttr(setAttr(b.xfs[style], "borderId", strconv.Itoa(bid)), "fillId", strconv.Itoa(fill))
	x = setAttr(setAttr(x, "applyBorder", "1"), "applyFill", "1")
	id, ok := b.seenXF[x]
	if !ok {
		id = len(b.xfs)
		b.xfs = append(b.xfs, x)
		b.fillOf, b.borderOf = append(b.fillOf, fill), append(b.borderOf, bid)
		b.seenXF[x] = id
	}
	return id
}

func (b *styleBook) sides(style int) borderXML {
	if style < 0 || style >= len(b.borderOf) {
		return borderXML{}
	}
	return b.borders[b.borderOf[style]]
}

func (b *styleBook) render() (string, error) {
	x := b.xml
	put := func(name string, count int, add string) error {
		i, j, err := section(x, name)
		if err != nil {
			return err
		}
		body := x[i:j]
		if strings.Contains(body[:strings.IndexByte(body, '>')], "count=") {
			body = setAttr(body, "count", strconv.Itoa(count))
		}
		x = x[:i] + body + add + x[j:]
		return nil
	}
	var bs, xs strings.Builder
	for _, v := range b.borders[b.oldBorder:] {
		bs.WriteString("<border>" + v.L.xml("left") + v.R.xml("right") + v.T.xml("top") + v.B.xml("bottom") + "<diagonal/></border>")
	}
	for _, v := range b.xfs[b.oldXF:] {
		xs.WriteString(v)
	}
	if b.newFill != "" {
		if err := put("fills", b.fills+1, b.newFill); err != nil {
			return "", err
		}
	}
	if err := put("borders", len(b.borders), bs.String()); err != nil {
		return "", err
	}
	return x, errors.Join(put("cellXfs", len(b.xfs), xs.String()))
}

// --- the text --------------------------------------------------------------------

type inBlock struct {
	kind rune
	ref  string // the place it was read from, or that of a similar block
	text string
	head []string
	recs []inRecord
}

type inRecord struct {
	ref   string
	cells []string
}

type inSheet struct {
	name   string
	page   map[string]string // Header, Footer of the printed page
	header map[string]string
	blocks []inBlock
}

var (
	reRef     = regexp.MustCompile(`\s*\[(-?\d+(?:-\d+)?)\]\s*$`)
	reDrawing = regexp.MustCompile(`^### Drawing \[(-?\d+(?:--?\d+)?)\]`)
	reLead    = regexp.MustCompile(`^(#{2,4} |\s*- )`)
)

func (in inSheet) marked() bool {
	for _, b := range in.blocks {
		if strings.Contains(b.text, changedMark) {
			return true
		}
		for _, r := range b.recs {
			if strings.Contains(strings.Join(r.cells, ""), changedMark) {
				return true
			}
		}
	}
	return false
}

func (s *sheetConv) marked() bool { return strings.Contains(s.out.String(), changedMark) }

func splitRow(l string) []string {
	l = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(l), "|"), "|")
	p := strings.Split(l, "|")
	for i := range p {
		p[i] = strings.TrimSpace(p[i])
	}
	return p
}

func parseSheetText(text string) (inSheet, error) {
	in := inSheet{header: map[string]string{}, page: map[string]string{}}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], " ")
		switch {
		case l == "":
		case strings.HasPrefix(l, "# ") && in.name == "":
			in.name = strings.TrimSpace(l[2:])
		case strings.HasPrefix(l, "> Header block: "):
			for _, p := range strings.Split(strings.TrimPrefix(l, "> Header block: "), " / ") {
				if k, v, ok := strings.Cut(p, " = "); ok {
					in.header[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
		case strings.HasPrefix(l, "> Page header: "):
			in.page["Header"] = strings.TrimPrefix(l, "> Page header: ")
		case strings.HasPrefix(l, "> Page footer: "):
			in.page["Footer"] = strings.TrimPrefix(l, "> Page footer: ")
		case strings.HasPrefix(l, "> "), strings.HasPrefix(l, "Comment on cell "):
		case strings.HasPrefix(l, strings.TrimSpace(checkHeading)):
			return in, nil
		case reDrawing.MatchString(l):
			b := inBlock{kind: 'd', ref: reDrawing.FindStringSubmatch(l)[1]}
			t := []string{l}
			for i+1 < len(lines) {
				n := lines[i+1]
				if strings.HasPrefix(n, "#") || strings.HasPrefix(n, "|") || strings.TrimSpace(n) != "" && !drawingLine(n) {
					break
				}
				i++
				if !strings.HasPrefix(n, "- cell text in the drawing") {
					t = append(t, n)
				}
			}
			b.text = strings.Join(t, "\n")
			in.blocks = append(in.blocks, b)
		case strings.HasPrefix(l, "| row |"):
			b := inBlock{kind: 't', head: splitRow(l)[1:]}
			i++ // the line of dashes
			for i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "|") {
				i++
				c := splitRow(lines[i])
				if len(c) != len(b.head)+1 {
					return in, fmt.Errorf("line %d: the record has %d columns, the table %d (write | inside a text as ｜)", i+1, len(c)-1, len(b.head))
				}
				b.recs = append(b.recs, inRecord{ref: c[0], cells: c[1:]})
			}
			in.blocks = append(in.blocks, b)
		case strings.HasPrefix(l, "- cell text in the drawing"):
		default:
			b := inBlock{kind: 'p'}
			if m := reRef.FindStringSubmatch(l); m != nil {
				b.ref = m[1]
				l = reRef.ReplaceAllString(l, "")
			} else {
				return in, fmt.Errorf("line %d: no [n] at the end, so it is not known what it should look like: %.60s", i+1, l)
			}
			b.text = strings.TrimSpace(reLead.ReplaceAllString(l, ""))
			in.blocks = append(in.blocks, b)
		}
	}
	if in.name == "" {
		return in, errors.New("the first line must be # and the name of the sheet")
	}
	return in, nil
}

var reDrawLine = regexp.MustCompile(`^(Columns \(lanes\):|Elements:|Arrows:|Other text in the drawing:|- |  - )`)

// drawingLine is true for a line that belongs to a drawing: a paragraph below
// one always ends with its place.
func drawingLine(l string) bool {
	if !reDrawLine.MatchString(l) {
		return false
	}
	if strings.HasPrefix(l, "- cell text in the drawing") {
		return true
	}
	return !reRef.MatchString(l) || strings.HasPrefix(l, "  - ") || strings.Contains(l, "→") || strings.Contains(l, "↔")
}

func sameText(a, b string) bool {
	f := func(s string) string {
		return strings.NewReplacer("<br>", "\n", "\u3000", " ").Replace(s)
	}
	return oneLine(f(a)) == oneLine(f(b)) && strings.Count(a, "<br>") == strings.Count(b, "<br>")
}

// --- cutting lines ------------------------------------------------------------------

// textUnits is a width in half-width characters.
func textUnits(s string) float64 {
	n := 0.0
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			n += 1.2 // wider in the proportional fonts used
		} else if r < 0x2E80 && r != '→' && r != '○' && r != '×' && r != '※' || r >= 0xFF61 && r <= 0xFF9F {
			n++
		} else {
			n += 2
		}
	}
	return n
}

const noLineStart = "、。，．）」』】〉》！？ー々ぁぃぅぇぉっゃゅょァィゥェォッャュョ・：；,.)!?:;]}"
const noLineEnd = "（「『【〈《([{"

// cutLines cuts a text to lines of at most width units: not inside a Latin
// word or a technical name, not before a closing mark or after an opening one.
func cutLines(s string, width float64) []string { return cutWords(s, width, width) }

// cutWords lets a single long name run to hard units before it cuts it, and
// then does so behind a sign.
func cutWords(s string, width, hard float64) []string {
	var out []string
	for _, part := range strings.Split(s, "<br>") {
		r := []rune(strings.TrimSpace(part))
		for len(r) > 0 {
			n, w := 0, 0.0
			for n < len(r) {
				u := textUnits(string(r[n]))
				if w+u > width && n > 0 {
					break
				}
				w += u
				n++
			}
			if n < len(r) {
				ok := func(k int) bool {
					a, b := r[k-1], r[k]
					word := func(c rune) bool { return c > ' ' && c < 0x2E80 && !strings.ContainsRune("/→", c) }
					return !(word(a) && word(b)) && !strings.ContainsRune(noLineStart, b) && !strings.ContainsRune(noLineEnd, a)
				}
				k := n
				for k > 1 && !ok(k) {
					k--
				}
				e := n // the end of the word at the edge
				for e < len(r) && r[e] > ' ' && r[e] < 0x2E80 {
					e++
				}
				if k > n/3 || k > 1 && textUnits(string(r[k:e])) <= width { // it fits on the next line
					n = k
				} else {
					if hard > width && textUnits(string(r[:e])) <= hard {
						n = e
					} else {
						for q := n; q > n/2; q-- {
							if strings.ContainsRune("_~/>-.,", r[q-1]) {
								n = q
								break
							}
						}
					}
				}
			}
			out = append(out, strings.TrimSpace(string(r[:n])))
			r = []rune(strings.TrimLeft(string(r[n:]), " "))
		}
		if len(strings.TrimSpace(part)) == 0 {
			out = append(out, "")
		}
	}
	return out
}

// --- laying out a sheet ----------------------------------------------------------

type outCell struct {
	style  int
	text   string
	copied bool // the template's own content, whatever its kind
}

// outRow is a row of the result: a copy of row src of the template, or cells
// of its own with the height of src.
type outRow struct {
	src    int
	cells  map[int]outCell // nil: a copy
	copied bool            // cells are the template's, but for their lines
	number *int            // the format of the line number, when it is not a copy
}

type sheetWriter struct {
	t       *template
	s       *tSheet
	rows    []outRow
	rep     WriteReport
	placed  []placed       // drawings that are copied
	newText map[int]string // by anchor
	drawn   []string       // anchors of drawings that are laid out new
	nextID  int
	header  bool     // a value of the header block is new
	names   []string // the sheets of the new workbook
	plain   bool     // the text marks nothing as changed: the template's yellow goes
}

// under is the fill beside a yellow cell: that of the row or title it is in.
func (w *sheetWriter) under(r, c, to int) int {
	b := w.t.styles
	for ; c <= to; c++ {
		x, ok := w.s.row(r).cells[c]
		if !ok || x.style >= len(b.fillOf) {
			return 0
		}
		if !b.yellow[b.fillOf[x.style]] {
			return b.fillOf[x.style]
		}
	}
	return 0
}

// clean takes the yellow off a copied cell when nothing is marked.
func (w *sheetWriter) clean(r, c, style int) int {
	if !w.plain {
		return style
	}
	return w.t.styles.with(style, change{yellow: -1, under: w.under(r, c, w.s.conv.maxC)})
}

func (w *sheetWriter) note(format string, a ...any) {
	w.rep.Notes = append(w.rep.Notes, fmt.Sprintf(format, a...))
}

func (w *sheetWriter) copyRows(a, b int) {
	for r := a; r <= b; r++ {
		w.rows = append(w.rows, outRow{src: r})
	}
}

// blank gives the formats of a template row without its texts.
func (w *sheetWriter) blank(src int) map[int]outCell {
	m := map[int]outCell{}
	for c, x := range w.s.row(src).cells {
		m[c] = outCell{style: x.style}
	}
	return m
}

func (w *sheetWriter) layout(in inSheet) error {
	s, blocks := w.s, w.s.conv.blocks
	byRef := map[string]int{}
	recOf := map[string][2]int{}
	for i, b := range blocks {
		key := string(b.kind) + s.conv.rows(b.a, b.b)
		if _, ok := byRef[key]; !ok {
			byRef[key] = i
		}
		for k, r := range b.recs {
			if ref := s.conv.rows(r.a, r.b); recOf[ref] == [2]int{} {
				recOf[ref] = [2]int{i + 1, k}
			}
		}
	}
	// the empty rows below a block go with it
	gap := func(i int) (int, int) {
		if !blocks[i].ownsRows() {
			return 1, 0
		}
		next := s.last + 1
		for _, b := range blocks[i+1:] {
			if b.ownsRows() {
				next = b.a
				break
			}
		}
		return blocks[i].b + 1, next - 1
	}
	first := s.last + 1
	for _, b := range blocks {
		if b.ownsRows() {
			first = min(first, b.a)
		}
	}
	w.copyRows(1, first-1)
	usedBlock := map[int]bool{}
	lastBlock := -1
	place := func(b inBlock) (int, bool) {
		k, ok := byRef[string(b.kind)+b.ref]
		if !ok && b.kind == 'p' { // any paragraph that covers this line
			k, ok = w.paragraphAt(b.ref)
		}
		return k, ok
	}
	var bad []error
	for n, b := range in.blocks {
		i := -1
		switch b.kind {
		case 't':
			for _, r := range b.recs {
				if at, ok := recOf[r.ref]; ok {
					i = at[0] - 1
					break
				}
			}
			if i < 0 { // all records are new: the table with the same titles
				for k, x := range blocks {
					if x.kind == 't' && strings.Join(x.head, "|") == strings.Join(b.head, "|") {
						i = k
						break
					}
				}
			}
			if i < 0 {
				bad = append(bad, fmt.Errorf("the table %q: no record names a record of the template in its first column", strings.Join(b.head, " | ")))
				continue
			}
			if len(blocks[i].bands) != len(b.head) {
				bad = append(bad, fmt.Errorf("the table %q has %d columns, that of the template %d", strings.Join(b.head, " | "), len(b.head), len(blocks[i].bands)))
				continue
			}
		default:
			k, ok := place(b)
			if !ok {
				bad = append(bad, fmt.Errorf("[%s]: the template has no such place (%.60s): give that of a similar block", b.ref, oneLine(b.text)))
				continue
			}
			i = k
		}
		tb := blocks[i]
		again := usedBlock[i]
		// a run is a list of paragraphs without a row between; more of them may
		// be asked for than the template has
		inRun, runA, runB := false, i, i
		if b.kind == 'p' {
			runA, runB = w.run(i)
			if n+1 < len(in.blocks) && in.blocks[n+1].kind == 'p' && runB > runA {
				k, ok := place(in.blocks[n+1])
				inRun = ok && k >= runA && k <= runB
			}
		}
		usedBlock[i] = true
		switch b.kind {
		case 'p':
			if sameText(tb.text, b.text) {
				w.copyRows(tb.a, tb.b)
				w.rep.Kept++
			} else {
				at := len(w.rows)
				w.paragraph(w.alike(tb, blocks[runA:runB+1], b.text), b.text)
				if runB > runA {
					w.runEnd(at, blocks[runB].b, inRun)
				}
				if again {
					w.rep.Added++
				} else {
					w.rep.Changed++
				}
			}
		case 't':
			w.table(tb, b, recOf, blocks)
		case 'd':
			if err := w.drawing(tb, b); err != nil {
				bad = append(bad, err)
			}
		}
		if tb.ownsRows() {
			a, e := gap(i)
			lastBlock = i
			more := false
			for _, x := range in.blocks[n+1:] {
				more = more || x.kind != 'd' || strings.Contains(x.text, "Arrows:")
			}
			if inRun {
				more, e = false, a-1 // the rows below the run come after its last one
			}
			if !inRun && (more || i != lastOwner(blocks)) {
				if i == lastOwner(blocks) { // its rest is the empty end of the sheet
					e = min(e, a)
				}
				w.copyRows(a, e)
			}
		}
	}
	if len(bad) > 0 {
		return errors.Join(bad...)
	}
	for i := range blocks {
		if !usedBlock[i] {
			w.rep.Removed++
		}
	}
	// the end of the sheet, with the frame's last line
	if k := lastOwner(blocks); k >= 0 {
		a := blocks[k].b + 1
		if lastBlock != k {
			a = min(a, s.last)
		}
		w.copyRows(a, s.last)
	}
	w.finish()
	w.rep.Rows = len(w.rows)
	return nil
}

// run is the list of paragraphs block i stands in, one right below the other.
func (w *sheetWriter) run(i int) (int, int) {
	bl := w.s.conv.blocks
	a, b := i, i
	for a > 0 && bl[a-1].kind == 'p' && bl[a-1].b+1 == bl[a].a {
		a--
	}
	for b+1 < len(bl) && bl[b+1].kind == 'p' && bl[b].b+1 == bl[b+1].a {
		b++
	}
	return a, b
}

var reNumbered = regexp.MustCompile(`^[0-9０-９]{1,3}[.)．]`)

func itemKind(text string) byte {
	text = strings.TrimSpace(strings.TrimPrefix(text, changedMark))
	switch {
	case reNumbered.MatchString(text):
		return '1'
	case strings.HasPrefix(text, "・"):
		return '.'
	}
	return 0
}

// alike is the paragraph of the same list whose look fits the text: a step
// with a number does not look like a point below a step.
func (w *sheetWriter) alike(tb xBlock, list []xBlock, text string) xBlock {
	kind := itemKind(text)
	if kind == 0 || itemKind(tb.text) == kind {
		return tb
	}
	best, far := tb, -1
	for _, b := range list {
		d := max(b.a-tb.a, tb.a-b.a)
		if itemKind(b.text) == kind && (far < 0 || d < far) {
			best, far = b, d
		}
	}
	return best
}

// runEnd puts the line below a list where the list ends now: below its last
// paragraph, and below no other.
func (w *sheetWriter) runEnd(from, last int, more bool) {
	st := w.t.styles
	for i := from; i < len(w.rows); i++ {
		o := &w.rows[i]
		for c, x := range o.cells {
			if c < w.s.conv.col0 {
				continue
			}
			line := sideXML{}
			if !more && i == len(w.rows)-1 {
				line = st.sides(w.s.row(last).cells[c].style).B
			}
			x.style = st.with(x.style, change{bottom: &line})
			o.cells[c] = x
		}
	}
}

// finish gives the sheet what every sheet of this format has: numbers and a
// line between the rows in column A down to the end, and a closed frame. The
// template is not taken as the example here, for its own sheets differ.
func (w *sheetWriter) finish() {
	conv, st := w.s.conv, w.t.styles
	if w.unchanged() {
		return
	}
	// where the frame of the template ends, and its right side
	right, half := 0, 0
	for c := conv.maxC; c <= conv.maxC+80; c++ {
		n := 0
		for r := conv.first; r <= conv.maxR; r++ {
			if conv.vline(r, c+1) {
				n++
			}
		}
		if 2*n > conv.maxR-conv.first+1 {
			right, half = c, n
		}
	}
	if half == 0 {
		return // no frame
	}
	end := 0
	for r := conv.first; r <= w.s.last; r++ {
		if conv.lineNo && conv.at(r, 1).text != "" {
			end = r
		}
		n := 0
		for c := conv.col0; c <= right; c++ {
			if b := w.bottom(r, c); b.Style == "medium" || b.Style == "thick" {
				n++
			}
		}
		if n*10 >= 8*(right-conv.col0+1) {
			end = max(end, r)
		}
	}
	if end == 0 {
		return
	}
	for len(w.rows) > 0 && w.rows[len(w.rows)-1].src > end {
		w.rows = w.rows[:len(w.rows)-1]
	}
	closing := sideXML{Style: "medium", In: `<color indexed="64"/>`}
	dotted := sideXML{Style: "hair", In: `<color indexed="64"/>`}
	number, line := w.numberStyle(dotted)
	sides := false // the frame has thick sides
	for r := conv.first; conv.lineNo && r <= end; r++ {
		sides = sides || st.sides(w.s.row(r).cells[right].style).R.Style == "medium"
	}
	n := len(w.rows)
	for i := conv.first - 1; i < n; i++ {
		o := &w.rows[i]
		inner := o.src == end && i < n-1 // the last row of the template, now amid others
		if o.cells == nil && (i == n-1 || inner) {
			o.cells, o.copied = w.whole(o.src), true
		}
		if o.cells != nil {
			from := conv.col0
			for c := from; c <= right; c++ {
				x, ok := o.cells[c]
				switch {
				case i == n-1:
					if !ok {
						x = outCell{style: w.s.row(o.src).cells[c].style}
					}
					x.style = st.with(x.style, change{bottom: &closing})
				case inner && ok && st.sides(x.style).B.Style == "medium":
					b := sideXML{}
					if conv.at(o.src, conv.col0).text != "" || len(conv.cuts(o.src)) > 0 {
						b = sideXML{Style: "thin", In: closing.In}
					}
					x.style = st.with(x.style, change{bottom: &b})
				default:
					continue
				}
				o.cells[c] = x
			}
		}
		if sides && i >= conv.first-1 { // the left and right side of the frame
			w.side(o, conv.col0, true, closing)
			w.side(o, right, false, closing)
		}
		// a thick line of the template's between two records of one table
		if tb := w.tableAt(o.src); o.cells != nil && i < n-1 && tb > 0 && tb == w.tableAt(w.rows[i+1].src) {
			thin := sideXML{Style: "thin", In: closing.In}
			for c, x := range o.cells {
				if c >= conv.col0 && st.sides(x.style).B.Style == "medium" {
					x.style = st.with(x.style, change{bottom: &thin})
					o.cells[c] = x
				}
			}
		}
		if !conv.lineNo || i < conv.first {
			continue
		}
		b, t := line, line
		if i == n-1 {
			b = closing
		}
		if i == conv.first {
			t = st.sides(w.s.row(conv.first).cells[1].style).B
		}
		if o.number == nil {
			o.number = new(int)
		}
		*o.number = st.with(number, change{top: &t, bottom: &b})
	}
}

// side gives a row the frame's line left or right of a column, when neither
// the cell nor the one beside it has it.
func (w *sheetWriter) side(o *outRow, col int, left bool, line sideXML) {
	st := w.t.styles
	style := func(c int) borderXML {
		if o.cells != nil {
			if x, ok := o.cells[c]; ok {
				return st.sides(x.style)
			}
		}
		return st.sides(w.s.row(o.src).cells[c].style)
	}
	own, next, ch := style(col).R, style(col+1).L, change{right: &line}
	if left {
		own, next, ch = style(col).L, style(col-1).R, change{left: &line}
	}
	if own.Style == "medium" || next.Style == "medium" {
		return
	}
	if o.cells == nil {
		o.cells, o.copied = w.whole(o.src), true
	}
	x, ok := o.cells[col]
	if !ok {
		x = outCell{style: w.s.row(o.src).cells[col].style}
	}
	x.style = st.with(x.style, ch)
	o.cells[col] = x
}

// tableAt is the table a template row is a record of, by its first row, or 0.
func (w *sheetWriter) tableAt(src int) int {
	for _, b := range w.s.conv.blocks {
		if b.kind == 't' && len(b.recs) > 0 && src >= b.recs[0].a && src <= b.b {
			return b.a
		}
	}
	return 0
}

// numberStyle is the usual format of a line number, and the line below it:
// the template's own when most numbers have one, else a dotted one.
func (w *sheetWriter) numberStyle(dotted sideXML) (int, sideXML) {
	conv := w.s.conv
	styles, lines := map[int]int{}, map[sideXML]int{}
	best, all := 0, 0
	line := dotted
	for r := conv.first + 1; r <= conv.maxR; r++ {
		if conv.at(r, 1).text == "" {
			continue
		}
		all++
		id := w.s.row(r).cells[1].style
		if styles[id]++; styles[id] > styles[best] {
			best = id
		}
		if b := w.bottom(r, 1); b.Style != "" && b.Style != "medium" {
			lines[b]++
		}
	}
	for b, n := range lines {
		if 2*n > all {
			line = b
		}
	}
	return best, line
}

// bottom is the line below a cell of the template, kept in it or in the next.
func (w *sheetWriter) bottom(r, c int) sideXML {
	if b := w.t.styles.sides(w.s.row(r).cells[c].style).B; b.Style != "" {
		return b
	}
	if x, ok := w.s.row(r + 1).cells[c]; ok {
		return w.t.styles.sides(x.style).T
	}
	return sideXML{}
}

// whole is a template row as cells of its own, texts included.
func (w *sheetWriter) whole(src int) map[int]outCell {
	m := map[int]outCell{}
	for c, x := range w.s.row(src).cells {
		m[c] = outCell{style: x.style, copied: true, text: w.s.conv.at(src, c).text}
	}
	return m
}

func lastOwner(blocks []xBlock) int {
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].ownsRows() {
			return i
		}
	}
	return -1
}

func (w *sheetWriter) paragraphAt(ref string) (int, bool) {
	a, _, _ := strings.Cut(ref, "-")
	n, err := strconv.Atoi(a)
	if err != nil {
		return 0, false
	}
	if w.s.conv.lineNo {
		n += w.s.conv.offset
	}
	for i, b := range w.s.conv.blocks {
		if b.kind == 'p' && n >= b.a && n <= b.b {
			return i, true
		}
	}
	return 0, false
}

// room is how many units fit between two columns: at most what the template
// itself put on a line there.
func (w *sheetWriter) room(a, b int) float64 {
	return math.Max(2, w.s.span(a, b)*w.s.unitsPerWide)
}

// paraRoom is the room for a paragraph: as much of the width as the longest
// line of the template takes in this sheet.
func (w *sheetWriter) paraRoom(col int) float64 {
	conv := w.s.conv
	full := w.room(col, conv.maxC)
	best := 0.0
	for _, b := range conv.blocks {
		if b.kind != 'p' {
			continue
		}
		for r := b.a; r <= b.b; r++ {
			t, _, f := conv.text(r, conv.col0, conv.maxC, false)
			if f > 0 {
				best = math.Max(best, textUnits(t)/w.room(f, conv.maxC))
			}
		}
	}
	if best < 0.3 {
		best = 0.9
	}
	return full * math.Min(best, 0.97)
}

// emptyText is a row of the template kept without its text.
const emptyText = "(empty)"

func (w *sheetWriter) paragraph(tb xBlock, text string) {
	conv, st := w.s.conv, w.t.styles
	yellow := strings.HasPrefix(text, changedMark)
	text = strings.TrimSpace(strings.TrimPrefix(text, changedMark))
	if text == emptyText {
		for r := tb.a; r <= tb.b; r++ {
			w.rows = append(w.rows, outRow{src: r, cells: w.blank(r)})
		}
		return
	}
	if at := conv.parts(tb.a); len(at) > 1 { // texts that stand apart: each in its place
		cells := w.blank(tb.a)
		for i, t := range strings.Split(text, strings.TrimSpace(apartMark)) {
			if t = strings.TrimSpace(t); t == "" {
				continue
			}
			if i >= len(at) {
				w.note("[%s] has %d texts side by side, the template %d: the rest is left out", conv.rows(tb.a, tb.b), i+1, len(at))
				break
			}
			x := cells[at[i].col]
			y := -1
			if yellow {
				y = 1
			}
			cells[at[i].col] = outCell{style: st.with(x.style, change{yellow: y, under: w.under(tb.a, at[i].col, conv.maxC)}), text: t}
		}
		w.rows = append(w.rows, outRow{src: tb.a, cells: cells})
		return
	}
	src := w.s.row(tb.a)
	var cols []int
	for c := conv.col0; c <= conv.maxC; c++ {
		if src.cells[c].text {
			cols = append(cols, c)
		}
	}
	if len(cols) == 0 {
		cols = []int{tb.col}
	}
	parts := []string{text}
	if len(cols) >= 2 && len([]rune(conv.at(tb.a, cols[0]).text)) <= 4 {
		if a, b, ok := strings.Cut(text, " "); ok && len([]rune(a)) <= 4 {
			parts = []string{a, strings.TrimSpace(b)}
		} else {
			parts = []string{"", text}
		}
	}
	col := cols[0]
	if len(parts) == 2 {
		col = cols[1]
	}
	lines := cutLines(parts[len(parts)-1], w.paraRoom(col))
	next := tb.a // the row whose look further lines take
	if tb.b > tb.a {
		next = tb.a + 1
		if f := w.firstText(next); f > 0 && f != col && len(parts) == 1 {
			// hanging lines start where the template starts them
			if f > col {
				lines = append(lines[:1:1], cutLines(strings.Join(lines[1:], ""), w.paraRoom(f))...)
			}
		}
	}
	for i, l := range lines {
		row, at := tb.a, col
		if i > 0 {
			row = next
			if f := w.firstText(next); next != tb.a && f > 0 {
				at = f
			}
		}
		cells := w.blank(row)
		to := at
		if yellow {
			for need := textUnits(l); to < conv.maxC && w.room(at, to) < need*0.95; {
				to++
			}
		}
		for c, x := range cells {
			if c < conv.col0 || c > conv.maxC {
				continue
			}
			ch := change{yellow: -1, under: w.under(row, c, conv.maxC)}
			if yellow && c >= at && c <= to {
				ch.yellow = 1
			}
			if len(lines) > 1 && next == tb.a { // one row of the template became several
				if i < len(lines)-1 {
					ch.bottom = &sideXML{}
				}
				if i > 0 {
					ch.top = &sideXML{}
				}
			}
			x.style = st.with(x.style, ch)
			cells[c] = x
		}
		if yellow {
			for c := at; c <= to; c++ {
				if _, ok := cells[c]; !ok {
					cells[c] = outCell{style: st.with(cells[at].style, change{yellow: 1})}
				}
			}
		}
		if i == 0 && len(parts) == 2 && parts[0] != "" {
			cells[cols[0]] = outCell{style: cells[cols[0]].style, text: parts[0]}
		}
		cells[at] = outCell{style: cells[at].style, text: l}
		w.rows = append(w.rows, outRow{src: row, cells: cells})
	}
}

func (w *sheetWriter) firstText(r int) int {
	_, _, f := w.s.conv.text(r, w.s.conv.col0, w.s.conv.maxC, false)
	return f
}

func (w *sheetWriter) table(tb xBlock, in inBlock, recOf map[string][2]int, blocks []xBlock) {
	if tb.headA > 0 {
		if strings.Join(tb.head, "|") == strings.Join(in.head, "|") {
			w.copyRows(tb.headA, tb.headB)
		} else {
			titles := append([]string(nil), in.head...)
			for i, b := range tb.bands { // the titles keep their colour
				for r := tb.headA; r <= tb.headB; r++ {
					if _, y, _ := w.s.conv.text(r, b.a, b.b, false); y {
						titles[i] = changedMark + in.head[i]
						break
					}
				}
			}
			w.record(tb, xRecord{a: tb.headA, b: tb.headB}, titles)
			w.rep.Changed++
		}
	}
	// empty records below a record go with it
	empty := func(k int) {
		a, b := tb.headB+1, tb.b
		if k >= 0 {
			a = tb.recs[k].b + 1
		} else if tb.headA == 0 {
			a = tb.a
		}
		if k+1 < len(tb.recs) {
			b = tb.recs[k+1].a - 1
		}
		w.copyRows(a, b)
	}
	empty(-1)
	from := len(w.rows)
	last := len(tb.recs) - 1
	like := -1
	seen := map[int]bool{}
	for _, r := range in.recs {
		at, ok := recOf[r.ref]
		if ok && len(blocks[at[0]-1].bands) == len(tb.bands) && blocks[at[0]-1].a == tb.a {
			like = at[1]
		}
		if like < 0 {
			like = 0
		}
		tr := tb.recs[like]
		same := ok && len(tr.cells) == len(r.cells)
		for i := range r.cells {
			same = same && sameText(tr.cells[i], r.cells[i])
		}
		switch {
		case same:
			w.copyRows(tr.a, tr.b)
			w.rep.Kept++
		default:
			w.record(tb, w.pattern(tb, tr, r.cells), r.cells)
			if ok && !seen[like] {
				w.rep.Changed++
			} else {
				w.rep.Added++
			}
		}
		if !seen[like] && like != last {
			empty(like)
		}
		seen[like] = true
	}
	w.rep.Removed += len(tb.recs) - len(seen)
	if last < 0 {
		return
	}
	// A form with many empty rows keeps its height: what the records take more
	// or less comes from them, and some stay.
	a, b := tb.recs[last].b+1, tb.b
	if n := b - a + 1; n >= 5 {
		want := max(3, n+tb.recs[last].b-tb.recs[0].a+1-(len(w.rows)-from))
		for ; want > n; want-- {
			w.copyRows(a, a)
		}
		w.copyRows(b-want+1, b)
		return
	}
	w.copyRows(a, b)
}

// pattern is the record whose look a new one takes: the named one, or when
// that has too few rows to show how a record goes on, a taller one.
func (w *sheetWriter) pattern(tb xBlock, tr xRecord, cells []string) xRecord {
	need := 1
	for i, b := range tb.bands {
		need = max(need, len(w.cutCell(tb, b, cells[i], w.reach(tb, tr, i, cells))))
	}
	if need <= tr.b-tr.a+1 || tr.b-tr.a >= 2 {
		return tr
	}
	best := tr
	for _, r := range tb.recs {
		if r.b-r.a > best.b-best.a {
			best = r
		}
	}
	return best
}

// bandRoom is the room of a table column: the longest line the template has
// there when it cut lines itself, else what the width allows.
func (w *sheetWriter) bandRoom(tb xBlock, b xBand) float64 {
	start := w.textCol(tb, b)
	full := w.room(start, b.b)
	longest := 0.0
	for _, r := range tb.recs {
		for q := r.a; q < r.b; q++ {
			t, _, _ := w.s.conv.text(q, b.a, b.b, false)
			n, _, _ := w.s.conv.text(q+1, b.a, b.b, false)
			if t != "" && n != "" && continues(t, n) {
				longest = math.Max(longest, textUnits(t))
			}
		}
	}
	if longest > full*0.6 {
		return math.Max(math.Min(longest, full*1.05), 4)
	}
	return full
}

// reach is the last column a cell's text may run to: past its own column when
// the next ones are empty and this row has no line between.
func (w *sheetWriter) reach(tb xBlock, tr xRecord, i int, cells []string) int {
	to := tb.bands[i].b
	for k := i + 1; k < len(tb.bands) && k < len(cells) && cells[k] == "" && !w.s.conv.vline(tr.a, tb.bands[k].a); k++ {
		to = tb.bands[k].b
	}
	return to
}

func (w *sheetWriter) cutCell(tb xBlock, b xBand, text string, reach int) []string {
	text = strings.TrimSpace(strings.TrimPrefix(text, changedMark))
	if reach > b.b {
		full := w.room(w.textCol(tb, b), reach)
		return cutWords(text, full, full)
	}
	return cutWords(text, w.bandRoom(tb, b), w.room(w.textCol(tb, b), b.b)*0.92)
}

// textCol is where the texts of a table column start.
func (w *sheetWriter) textCol(tb xBlock, b xBand) int {
	n := map[int]int{}
	best := b.a
	for _, r := range tb.recs {
		if _, _, f := w.s.conv.text(r.a, b.a, b.b, false); f > 0 {
			n[f]++
			if n[f] > n[best] {
				best = f
			}
		}
	}
	return best
}

func (w *sheetWriter) record(tb xBlock, tr xRecord, cells []string) {
	conv, st := w.s.conv, w.t.styles
	lines := make([][]string, len(cells))
	n := 1
	for i, c := range cells {
		lines[i] = w.cutCell(tb, tb.bands[i], c, w.reach(tb, tr, i, cells))
		n = max(n, len(lines[i]))
	}
	rowOf := func(i int) int {
		switch {
		case i == 0:
			return tr.a
		case i == n-1:
			return tr.b
		case tr.a+1 < tr.b:
			return min(tr.a+i, tr.b-1)
		}
		return tr.a
	}
	bandOf := func(c int) int {
		for i, b := range tb.bands {
			if c >= b.a && c <= b.b {
				return i
			}
		}
		return -1
	}
	// columns the template left empty all through are no part of the table read,
	// but of the record all the same
	from, to := tb.bands[0].a, max(tb.bands[len(tb.bands)-1].b, conv.maxC)
	for i := 0; i < n; i++ {
		src := rowOf(i)
		out := w.blank(src)
		for c := from; c <= to; c++ {
			x, ok := out[c]
			if !ok {
				continue
			}
			ch := change{}
			if i > 0 { // no line inside the record
				ch.top = &sideXML{}
			} else if src != tr.a {
				t := st.sides(w.s.row(tr.a).cells[c].style).T
				ch.top = &t
			}
			if i < n-1 {
				ch.bottom = &sideXML{}
			} else {
				b := st.sides(w.s.row(tr.b).cells[c].style).B
				ch.bottom = &b
			}
			if k := bandOf(c); k >= 0 {
				ch.yellow, ch.under = -1, w.under(src, c, tb.bands[k].b)
				if strings.HasPrefix(cells[k], changedMark) {
					ch.yellow = 1
				}
			}
			x.style = st.with(x.style, ch)
			out[c] = x
		}
		for k, b := range tb.bands {
			if i >= len(lines[k]) || lines[k][i] == "" {
				continue
			}
			col := w.textCol(tb, b)
			if _, _, f := conv.text(tr.a, b.a, b.b, false); f > 0 {
				col = f
			}
			x, ok := out[col]
			if !ok {
				x = outCell{style: w.s.row(tr.a).cells[col].style}
			}
			// alignment and font of the template's text cell, lines of this row
			if s := w.s.row(tr.a).cells[col]; s.text {
				own := st.sides(x.style)
				y := -1
				if strings.HasPrefix(cells[k], changedMark) {
					y = 1
				}
				x.style = st.with(s.style, change{top: &own.T, bottom: &own.B, yellow: y, under: w.under(tr.a, col, b.b)})
			}
			x.text = lines[k][i]
			out[col] = x
		}
		w.rows = append(w.rows, outRow{src: src, cells: out})
	}
}

// --- the sheet as XML ---------------------------------------------------------------

func escapeText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (w *sheetWriter) sheetData(in inSheet) (string, int) {
	conv := w.s.conv
	var b strings.Builder
	b.WriteString("<sheetData>")
	lost := 0
	for i, o := range w.rows {
		r := i + 1
		src := w.s.row(o.src)
		fmt.Fprintf(&b, `<row r="%d"%s>`, r, src.attrs)
		var cols []int
		if o.cells == nil {
			for c := range src.cells {
				cols = append(cols, c)
			}
			if w.plain {
				x := *src
				x.cells = map[int]tCell{}
				for c, t := range src.cells {
					t.style = w.clean(o.src, c, t.style)
					x.cells[c] = t
				}
				src = &x
			}
		} else {
			for c := range o.cells {
				cols = append(cols, c)
			}
		}
		if o.number != nil && !slices.Contains(cols, 1) {
			cols = append(cols, 1)
		}
		sort.Ints(cols)
		key := ""
		for _, c := range cols {
			ref := colName(c) + strconv.Itoa(r)
			if conv.lineNo && c == 1 && r >= conv.first {
				t := src.cells[1]
				if o.number != nil {
					fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%d</v></c>`, ref, w.clean(o.src, 1, *o.number), r-conv.offset)
				} else if n := r - conv.offset; n > 0 && conv.at(o.src, 1).text != "" {
					fmt.Fprintf(&b, `<c r="%s" s="%d"><v>%d</v></c>`, ref, t.style, n)
				} else {
					writeCopy(&b, ref, t)
				}
				continue
			}
			if o.cells != nil {
				x := o.cells[c]
				x.style = w.clean(o.src, c, x.style)
				if x.copied {
					t := src.cells[c]
					t.style = x.style
					writeCopy(&b, ref, t)
					continue
				}
				if x.text == "" {
					fmt.Fprintf(&b, `<c r="%s" s="%d"/>`, ref, x.style)
				} else {
					fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, x.style, escapeText(strings.ReplaceAll(x.text, "｜", "|")))
				}
				continue
			}
			t := src.cells[c]
			if conv.lineNo && r < conv.first { // the header block: a label, then its value
				text := conv.at(o.src, c).text
				if v, ok := in.header[key]; ok && key != "" && text != "" && text != v {
					fmt.Fprintf(&b, `<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, t.style, escapeText(v))
					key = ""
					w.header = true
					continue
				}
				if text != "" {
					if key == "" {
						key = text
					} else {
						key = ""
					}
				}
			}
			switch {
			case o.src == r && t.f != "":
				t.raw = t.f + t.raw
			case t.calc:
				lost++
			}
			writeCopy(&b, ref, t)
		}
		b.WriteString("</row>")
	}
	b.WriteString("</sheetData>")
	return b.String(), lost
}

func writeCopy(b *strings.Builder, ref string, t tCell) {
	typ := ""
	if t.typ != "" && t.raw != "" {
		typ = ` t="` + t.typ + `"`
	}
	if t.raw == "" {
		fmt.Fprintf(b, `<c r="%s" s="%d"/>`, ref, t.style)
		return
	}
	fmt.Fprintf(b, `<c r="%s" s="%d"%s>%s</c>`, ref, t.style, typ, t.raw)
}

var (
	reDimension = regexp.MustCompile(`<dimension [^>]*/>`)
	reDropped   = regexp.MustCompile(`(?s)<(mergeCells|conditionalFormatting|dataValidations|rowBreaks|hyperlinks|autoFilter|tableParts|ignoredErrors)[ >].*?</(mergeCells|conditionalFormatting|dataValidations|rowBreaks|hyperlinks|autoFilter|tableParts|ignoredErrors)>`)
	reTabOn     = regexp.MustCompile(` tabSelected="1"`)
	reSelection = regexp.MustCompile(`<selection [^>]*/>`)
)

func (w *sheetWriter) xml(in inSheet) string {
	head, tail := w.s.xml[:w.s.from], w.s.xml[w.s.to:]
	for name, was := range map[string]string{"Header": w.s.conv.pageHead, "Footer": w.s.conv.pageFoot} {
		if t, ok := in.page[name]; ok && t != was {
			re := regexp.MustCompile("(?s)<(odd|even|first)" + name + ">.*?</(odd|even|first)" + name + ">")
			tail = re.ReplaceAllStringFunc(tail, func(m string) string {
				return m[:strings.IndexByte(m, '>')+1] + escapeText(t) + m[strings.LastIndex(m, "<"):]
			})
		}
	}
	data, lost := w.sheetData(in)
	head = reDimension.ReplaceAllString(head, fmt.Sprintf(`<dimension ref="A1:%s%d"/>`, colName(max(w.s.conv.maxC, 1)), len(w.rows)))
	head = reSelection.ReplaceAllString(reTabOn.ReplaceAllString(head, ""), "")
	if w.unchanged() && !w.header {
		return head + w.s.xml[w.s.from:w.s.to] + tail
	}
	if lost > 0 {
		w.note("%d formula(s) were replaced by their last value", lost)
	}
	if w.unchanged() {
		return head + data + tail
	}
	merges := w.merges()
	for _, m := range reDropped.FindAllStringSubmatch(tail, -1) {
		if m[1] != "mergeCells" && m[1] != "hyperlinks" {
			w.note("%s of the template is left out", m[1])
		}
	}
	links := w.links(tail)
	tail = reDropped.ReplaceAllString(tail, "")
	if links != "" { // its place: before the print setup
		at := len(tail)
		for _, t := range []string{"<printOptions", "<pageMargins", "<pageSetup", "<headerFooter", "<rowBreaks", "<drawing", "<legacyDrawing", "</worksheet>"} {
			if i := strings.Index(tail, t); i >= 0 {
				at = min(at, i)
			}
		}
		tail = tail[:at] + links + tail[at:]
	}
	return head + data + merges + tail
}

func colNumber(name string) int {
	n := 0
	for _, r := range name {
		n = n*26 + int(r-'A') + 1
	}
	return n
}

var reLink = regexp.MustCompile(`<hyperlink ref="([A-Z]+)\d+[^"]*"[^>]*?location="[^"]*"`)

// links makes the contents list lead to its sheets again: where the template
// has a column of links to sheets, every text there that names one gets one.
func (w *sheetWriter) links(tail string) string {
	cols := map[int]bool{}
	for _, m := range reLink.FindAllStringSubmatch(tail, -1) {
		cols[colNumber(m[1])] = true
	}
	var b strings.Builder
	n := 0
	for i, o := range w.rows {
		for c := range w.s.row(o.src).cells {
			if !cols[c] {
				continue
			}
			text := w.s.conv.at(o.src, c).text
			if o.cells != nil {
				text = o.cells[c].text
			}
			for _, name := range w.names {
				if text != "" && sheetKey(text) == sheetKey(name) {
					fmt.Fprintf(&b, `<hyperlink ref="%s%d" location="%s" display="%s"/>`, colName(c), i+1,
						escapeText("'"+strings.ReplaceAll(name, "'", "''")+"'!A1"), escapeText(text))
					n++
					break
				}
			}
		}
	}
	if n == 0 {
		return ""
	}
	return "<hyperlinks>" + b.String() + "</hyperlinks>"
}

func (w *sheetWriter) unchanged() bool {
	if len(w.rows) != w.s.last {
		return false
	}
	for i, o := range w.rows {
		if o.cells != nil || o.src != i+1 {
			return false
		}
	}
	return len(w.drawn) == 0 && !w.plain
}

var reMerge = regexp.MustCompile(`<mergeCell ref="([A-Z]+)(\d+):([A-Z]+)(\d+)"/>`)

// merges moves the merged areas along with rows that are copied whole.
func (w *sheetWriter) merges() string {
	var out []string
	all := reMerge.FindAllStringSubmatch(w.s.xml, -1)
	kept := map[int]bool{}
	for i := range w.rows {
		for k, m := range all {
			a, _ := strconv.Atoi(m[2])
			b, _ := strconv.Atoi(m[4])
			if w.rows[i].src != a || i+b-a >= len(w.rows) {
				continue
			}
			whole := true
			for q := 0; q <= b-a; q++ {
				o := w.rows[i+q]
				whole = whole && o.src == a+q && (o.cells == nil || o.copied || a == b)
			}
			if whole {
				out = append(out, fmt.Sprintf(`<mergeCell ref="%s%d:%s%d"/>`, m[1], i+1, m[3], i+1+b-a))
				kept[k] = true
			}
		}
	}
	if len(kept) < len(all) {
		w.note("%d merged area(s) lie in changed parts and are not merged again", len(all)-len(kept))
	}
	if len(out) == 0 {
		return ""
	}
	return fmt.Sprintf(`<mergeCells count="%d">%s</mergeCells>`, len(out), strings.Join(out, ""))
}

// --- the package -----------------------------------------------------------------------

type sheetText struct {
	index int // 1-based sheet of the template
	file  string
	in    inSheet
}

var reSheetFile = regexp.MustCompile(`^(\d+)([a-z]?)_.*\.md$`)

// readTexts reads the sheet files of a folder, in the order of their names:
// 03_x.md is made like sheet 3 of the template, and so is 03b_y.md.
func readTexts(dir string, sheets int) ([]sheetText, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []sheetText
	names := map[string]string{}
	for _, it := range items {
		m := reSheetFile.FindStringSubmatch(it.Name())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > sheets {
			return nil, fmt.Errorf("%s: the template has no sheet %d", it.Name(), n)
		}
		b, err := os.ReadFile(filepath.Join(dir, it.Name()))
		if err != nil {
			return nil, err
		}
		in, err := parseSheetText(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", it.Name(), err)
		}
		if len([]rune(in.name)) > 31 || strings.ContainsAny(in.name, `:\/?*[]`) {
			return nil, fmt.Errorf("%s: Excel does not take the sheet name %q (at most 31 characters, none of : \\ / ? * [ ])", it.Name(), in.name)
		}
		if other := names[strings.ToLower(in.name)]; other != "" {
			return nil, fmt.Errorf("%s and %s have the same sheet name", other, it.Name())
		}
		names[strings.ToLower(in.name)] = it.Name()
		out = append(out, sheetText{n, it.Name(), in})
	}
	if len(out) == 0 {
		return nil, errors.New("no sheet file (NN_name.md) in the folder")
	}
	return out, nil
}

// WriteWorkbook makes out from the template and the sheet files in dir. Only
// sheets with a file are in the result.
func WriteWorkbook(templateFile, dir, out string) ([]WriteReport, error) {
	if !strings.EqualFold(filepath.Ext(out), ".xlsx") || !strings.EqualFold(filepath.Ext(templateFile), ".xlsx") {
		return nil, errors.New("template and result must be .xlsx files")
	}
	if _, err := os.Stat(out); err == nil {
		return nil, fmt.Errorf("%s exists already: give another name", out)
	}
	data, err := os.ReadFile(templateFile)
	if err != nil {
		return nil, err
	}
	t, err := openTemplate(data)
	if err != nil {
		return nil, err
	}
	texts, err := readTexts(dir, len(t.sheets))
	if err != nil {
		return nil, err
	}
	p := &packer{t: t, add: map[string]string{}}
	var reps []WriteReport
	for i, x := range texts {
		s := t.sheets[x.index-1]
		if s.conv == nil {
			return nil, fmt.Errorf("%s: sheet %d of the template has no cells", x.file, x.index)
		}
		w := &sheetWriter{t: t, s: s, newText: map[int]string{}, nextID: 5000, rep: WriteReport{Sheet: x.in.name}}
		w.plain = !x.in.marked() && s.conv.marked()
		for _, y := range texts {
			w.names = append(w.names, y.in.name)
		}
		if err := w.layout(x.in); err != nil {
			return nil, fmt.Errorf("%s: %w", x.file, err)
		}
		if err := p.sheet(w, x, i+1); err != nil {
			return nil, fmt.Errorf("%s: %w", x.file, err)
		}
		reps = append(reps, w.rep)
	}
	b, err := p.pack(texts)
	if err != nil {
		return nil, err
	}
	// read it again: what was asked for must be there
	docs, err := XLSXMarkdown(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("the result could not be read again: %w", err)
	}
	have := map[string]bool{}
	for _, x := range texts {
		have[sheetKey(x.in.name)] = true
	}
	for i := range docs {
		reps[i].Notes = append(reps[i].Notes, compareTexts(texts[i].in, docs[i].Text)...)
		if l := t.missingSheets(docs[i].Text, have); len(l) > 0 {
			reps[i].Notes = append(reps[i].Notes, "the text names sheets that are not in this workbook: "+strings.Join(l, ", "))
		}
	}
	if notes, ok, _ := readTemplateNotes(templateFile); ok && len(reps) > 0 {
		var gone []string
		for _, x := range notes.Sheets {
			if x.Use == "always" && !have[sheetKey(x.Sheet)] {
				gone = append(gone, x.Sheet)
			}
		}
		if len(gone) > 0 {
			reps[0].Notes = append(reps[0].Notes, "sheets the project's notes want in every document are missing: "+strings.Join(gone, ", "))
		}
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	_, err = f.Write(b)
	return reps, errors.Join(err, f.Close())
}

func sheetKey(s string) string {
	return strings.ToLower(strings.NewReplacer("☆", "", "★", "", " ", "", "\u3000", "").Replace(s))
}

var reSheetRef = regexp.MustCompile(`(?:シート|[Ss]heet)\s*[「"“『]([^」"”』]{1,40})[」"”』]|「([^」]{1,40})」\s*シート`)

// missingSheets are the sheets a text refers to that the workbook has not:
// those named in quotes, and sheets of the template named after "sheet".
func (t *template) missingSheets(text string, have map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	add := func(name string) {
		k := sheetKey(name)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		for h := range have { // a name may be given in short
			if strings.Contains(h, k) || strings.Contains(k, h) {
				return
			}
		}
		out = append(out, strings.TrimSpace(name))
	}
	for _, m := range reSheetRef.FindAllStringSubmatch(text, -1) {
		add(m[1] + m[2])
	}
	flat := sheetKey(text)
	for _, s := range t.sheets {
		if k := sheetKey(s.name); strings.Contains(flat, "sheet"+k) || strings.Contains(flat, "シート"+k) {
			add(s.name)
		}
	}
	return out
}

// compareTexts lists what was asked for and is not in the result as read.
func compareTexts(want inSheet, got string) []string {
	have, err := parseSheetText(got)
	if err != nil {
		return []string{"the result could not be compared: " + err.Error()}
	}
	key := func(s string) string {
		return strings.NewReplacer("<br>", "", " ", "", "\u3000", "", "…", "").Replace(s)
	}
	n := map[string]int{}
	var arrows []string
	collect := func(in inSheet, use func(string)) {
		for _, b := range in.blocks {
			switch b.kind {
			case 'p':
				if b.text != emptyText {
					use(key(b.text))
				}
			case 't':
				for _, r := range b.recs {
					use(key(strings.Join(r.cells, "|")))
				}
			case 'd':
				f := parseFlow(b.text)
				for _, a := range f.arrows {
					use("arrow " + key(a.from+">"+a.label+">"+a.to))
				}
				for _, e := range f.nodes {
					use("box " + key(strings.ReplaceAll(e.text, keptSlash, " / ")))
				}
			}
		}
	}
	collect(have, func(k string) { n[k]++ })
	var miss []string
	// what was cut differently still stands there from line to line
	var flat strings.Builder
	for _, l := range strings.Split(got, "\n") {
		flat.WriteString(key(reLead.ReplaceAllString(reRef.ReplaceAllString(l, ""), "")))
	}
	all := flat.String()
	collect(want, func(k string) {
		if n[k] > 0 {
			n[k]--
			return
		}
		if strings.HasPrefix(k, "arrow ") {
			arrows = append(arrows, k)
			return
		}
		if !strings.Contains(all, strings.TrimPrefix(k, "box ")) {
			miss = append(miss, k)
		}
	})
	var out []string
	short := func(l []string) string {
		for i := range l {
			if r := []rune(l[i]); len(r) > 50 {
				l[i] = string(r[:50]) + "…"
			}
		}
		return strings.Join(l[:min(len(l), 5)], "; ")
	}
	if len(miss) > 0 {
		out = append(out, fmt.Sprintf("read again, %d text(s) come out otherwise: %s", len(miss), short(miss)))
	}
	if len(arrows) > 0 {
		out = append(out, fmt.Sprintf("read again, %d arrow(s) come out otherwise: %s", len(arrows), short(arrows)))
	}
	return out
}

type packer struct {
	t   *template
	add map[string]string // new and changed parts
	ct  strings.Builder
}

func (p *packer) sheet(w *sheetWriter, x sheetText, n int) error {
	part := fmt.Sprintf("xl/worksheets/out%d.xml", n)
	p.add[part] = w.xml(x.in)
	fmt.Fprintf(&p.ct, `<Override PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, part)
	relName := func(q string) string {
		i := strings.LastIndex(q, "/")
		return q[:i] + "/_rels" + q[i:] + ".rels"
	}
	rels, err := p.t.z.raw(relName(w.s.part))
	if err != nil {
		return nil // a sheet without relationships
	}
	if w.s.drawing != "" {
		dp := fmt.Sprintf("xl/drawings/out%d.xml", n)
		p.add[dp] = w.drawingXML()
		fmt.Fprintf(&p.ct, `<Override PartName="/%s" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`, dp)
		if r, err := p.t.z.raw(relName(w.s.drawing)); err == nil {
			p.add[relName(dp)] = r
		}
		base := w.s.drawing[strings.LastIndex(w.s.drawing, "/")+1:]
		rels = regexp.MustCompile(`Target="[^"]*/`+regexp.QuoteMeta(base)+`"`).ReplaceAllString(rels, `Target="../drawings/`+dp[len("xl/drawings/"):]+`"`)
	}
	p.add[relName(part)] = rels
	return nil
}

var (
	reDefinedName = regexp.MustCompile(`(?s)<definedName [^>]*>[^<]*</definedName>`)
	reSheets      = regexp.MustCompile(`(?s)<sheets>.*?</sheets>`)
	reNames       = regexp.MustCompile(`(?s)<definedNames>.*?</definedNames>`)
	reAreaEnd     = regexp.MustCompile(`\$(\d+)$`)
	reRel         = regexp.MustCompile(`<Relationship [^>]*/>`)
	reOverride    = regexp.MustCompile(`<Override [^>]*/>`)
)

func (p *packer) pack(texts []sheetText) ([]byte, error) {
	z := p.t.z
	wb, err := z.raw("xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	rels, err := z.raw("xl/_rels/workbook.xml.rels")
	if err != nil {
		return nil, err
	}
	ct, err := z.raw("[Content_Types].xml")
	if err != nil {
		return nil, err
	}
	drop := map[string]bool{"xl/calcChain.xml": true}
	for _, s := range p.t.sheets {
		drop[s.part] = true
		if s.drawing != "" {
			drop[s.drawing] = true
		}
	}
	var sheets, newRels strings.Builder
	for i, x := range texts {
		fmt.Fprintf(&sheets, `<sheet name="%s" sheetId="%d" r:id="rIdOut%d"/>`, escapeText(x.in.name), i+1, i+1)
		fmt.Fprintf(&newRels, `<Relationship Id="rIdOut%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/out%d.xml"/>`, i+1, i+1)
	}
	wb = reSheets.ReplaceAllLiteralString(wb, "<sheets>"+sheets.String()+"</sheets>")
	names := ""
	for _, d := range reDefinedName.FindAllString(wb, -1) {
		name := xmlAttr(d, "name")
		if name != "_xlnm.Print_Titles" && name != "_xlnm.Print_Area" || strings.Contains(d, "#REF!") {
			continue
		}
		id, err := strconv.Atoi(xmlAttr(d, "localSheetId"))
		if err != nil {
			continue
		}
		for i, x := range texts {
			if x.index != id+1 {
				continue
			}
			ref := d[strings.IndexByte(d, '>')+1 : strings.LastIndex(d, "<")]
			if k := strings.LastIndex(ref, "!"); k >= 0 && !strings.Contains(ref, ",") {
				ref = ref[k+1:]
				if name == "_xlnm.Print_Area" {
					ref = reAreaEnd.ReplaceAllString(ref, "$$"+strconv.Itoa(p.rowsOf(i+1)))
				}
				names += fmt.Sprintf(`<definedName name="%s" localSheetId="%d">'%s'!%s</definedName>`, name, i, escapeText(strings.ReplaceAll(x.in.name, "'", "''")), ref)
			}
		}
	}
	if names != "" {
		names = "<definedNames>" + names + "</definedNames>"
	}
	if reNames.MatchString(wb) {
		wb = reNames.ReplaceAllLiteralString(wb, names)
	}
	wb = regexp.MustCompile(` (firstSheet|activeTab)="\d+"`).ReplaceAllString(wb, "")
	rels = reRel.ReplaceAllStringFunc(rels, func(r string) string {
		if t := xmlAttr(r, "Type"); strings.HasSuffix(t, "/worksheet") || strings.HasSuffix(t, "/calcChain") {
			return ""
		}
		return r
	})
	rels = strings.Replace(rels, "</Relationships>", newRels.String()+"</Relationships>", 1)
	ct = reOverride.ReplaceAllStringFunc(ct, func(o string) string {
		if drop[strings.TrimPrefix(xmlAttr(o, "PartName"), "/")] {
			return ""
		}
		return o
	})
	ct = strings.Replace(ct, "</Types>", p.ct.String()+"</Types>", 1)
	p.add["xl/workbook.xml"], p.add["xl/_rels/workbook.xml.rels"], p.add["[Content_Types].xml"] = wb, rels, ct
	if p.add["xl/styles.xml"], err = p.t.styles.render(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name string, data []byte) error {
		f, err := zw.Create(name)
		if err == nil {
			_, err = f.Write(data)
		}
		return err
	}
	if err := put("[Content_Types].xml", []byte(ct)); err != nil {
		return nil, err
	}
	var parts []string
	for name := range z.files {
		parts = append(parts, name)
	}
	for name := range p.add {
		if z.files[name] == nil {
			parts = append(parts, name)
		}
	}
	sort.Strings(parts)
	for _, name := range parts {
		dir, base := name[:strings.LastIndex(name, "/")+1], name[strings.LastIndex(name, "/")+1:]
		relOf := strings.TrimSuffix(dir, "_rels/") + strings.TrimSuffix(base, ".rels")
		if name == "[Content_Types].xml" || strings.HasSuffix(name, "/") || drop[name] || strings.HasSuffix(dir, "_rels/") && drop[relOf] {
			continue
		}
		d, ok := p.add[name]
		if !ok {
			if d, err = z.raw(name); err != nil {
				return nil, err
			}
		}
		if err := put(name, []byte(d)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *packer) rowsOf(n int) int {
	return strings.Count(p.add[fmt.Sprintf("xl/worksheets/out%d.xml", n)], "<row ")
}
