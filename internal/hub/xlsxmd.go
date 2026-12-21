package hub

import (
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Design documents from Japan are often drawn on "graph paper" sheets: many
// narrow columns, tables made of borders alone, a sentence cut over several
// rows, the flow in shapes. XLSXMarkdown turns such a sheet into Markdown:
// borders become tables, cut lines are joined, shapes and arrows become a list
// of steps. It reads the file only, so the same file always gives the same
// text; what it had to guess is listed in Issues.

// SheetDoc is one sheet as Markdown.
type SheetDoc struct {
	Index    int // 1-based place in the workbook
	Name     string
	Hidden   bool
	Text     string
	Pictures int
	Diagrams int // drawings with arrows
	Issues   []string
	Media    []SheetPicture
	look     bool
	// the area that holds something, 1-based, for a picture of the sheet
	LastRow, LastCol int
}

// SheetPicture is a picture pasted into a sheet, as it is in the workbook.
type SheetPicture struct {
	File string // its name beside the sheet's text
	Row  int
	Data []byte
}

// NeedsPicture is true when the text alone may not tell what the sheet shows.
func (d SheetDoc) NeedsPicture() bool {
	return d.LastRow > 0 && (d.Pictures > 0 || d.Diagrams > 0 || d.look)
}

const (
	changedMark = "◆"
	maxPictures = 40       // of one sheet
	maxPicture  = 10 << 20 // bytes
)

var pictureExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// xBool is an element such as <strike/>, on unless val says no.
type xBool struct {
	Val string `xml:"val,attr"`
}

func (b *xBool) on() bool { return b != nil && b.Val != "0" && b.Val != "false" }

type xRich struct {
	T string `xml:"t"`
	R []struct {
		P struct {
			Strike *xBool `xml:"strike"`
		} `xml:"rPr"`
		T string `xml:"t"`
	} `xml:"r"`
}

func (r xRich) text() string {
	s := r.T
	for _, x := range r.R {
		if x.P.Strike.on() && strings.TrimSpace(x.T) != "" {
			s += "~~" + x.T + "~~"
		} else {
			s += x.T
		}
	}
	return s
}

type xSide struct {
	Style string `xml:"style,attr"`
}

func (s xSide) on() bool { return s.Style != "" && s.Style != "none" }

type xStyles struct {
	Fonts []struct {
		Strike *xBool `xml:"strike"`
	} `xml:"fonts>font"`
	Fills []struct {
		P struct {
			Type string `xml:"patternType,attr"`
			FG   struct {
				RGB  string  `xml:"rgb,attr"`
				Tint float64 `xml:"tint,attr"`
			} `xml:"fgColor"`
		} `xml:"patternFill"`
	} `xml:"fills>fill"`
	Borders []struct {
		L xSide `xml:"left"`
		R xSide `xml:"right"`
		T xSide `xml:"top"`
		B xSide `xml:"bottom"`
	} `xml:"borders>border"`
	XF []struct {
		Font   int `xml:"fontId,attr"`
		Fill   int `xml:"fillId,attr"`
		Border int `xml:"borderId,attr"`
	} `xml:"cellXfs>xf"`
}

type xCell struct {
	text        string
	l, r, t, b  bool // borders
	yellow      bool
	gray        bool
	merged      bool
	origR, orgC int // top left cell of its merged area
}

type sheetConv struct {
	g            map[[2]int]*xCell
	used         map[[2]int]bool // cells whose text is in the output
	first, col0  int             // the first row and column of the body
	maxR, maxC   int
	offset       int // Excel row minus the line number printed in column A
	lineNo       bool
	out          strings.Builder
	issues       []string
	guessedWords []string
	blocks       []xBlock // what was written, with the rows it came from (xlsxwrite.go)
	look         bool     // an issue that a picture of the sheet can settle
	// the last table with a title row, for one that goes on below it
	pageHead  string // of the printed page, with Excel's codes
	pageFoot  string
	colUnits  float64
	headBands []xBand
	head      []string
}

// issue notes something that a picture of the sheet can settle, note something
// it cannot.
func (s *sheetConv) issue(format string, a ...any) {
	s.note(format, a...)
	s.look = true
}

func (s *sheetConv) note(format string, a ...any) {
	if len(s.issues) < 20 {
		s.issues = append(s.issues, fmt.Sprintf(format, a...))
	}
}

// XLSXMarkdown converts every sheet of a workbook.
func XLSXMarkdown(r io.ReaderAt, size int64) ([]SheetDoc, error) {
	z, err := openOfficeZip(r, size)
	if err != nil {
		return nil, err
	}
	var wb struct {
		Pr struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets []struct {
			Name  string `xml:"name,attr"`
			State string `xml:"state,attr"`
			RID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := z.decode("xl/workbook.xml", &wb); err != nil {
		return nil, err
	}
	target := z.rels("xl/workbook.xml")
	var sst struct {
		SI []xRich `xml:"si"`
	}
	if z.files["xl/sharedStrings.xml"] != nil {
		if err := z.decode("xl/sharedStrings.xml", &sst); err != nil {
			return nil, err
		}
	}
	var st xStyles
	if z.files["xl/styles.xml"] != nil {
		if err := z.decode("xl/styles.xml", &st); err != nil {
			return nil, err
		}
	}
	dates := xlsxDateStyles(z)
	date1904 := wb.Pr.Date1904 == "1" || wb.Pr.Date1904 == "true"
	var docs []SheetDoc
	for i, sh := range wb.Sheets {
		doc := SheetDoc{Index: i + 1, Name: sh.Name, Hidden: sh.State != "" && sh.State != "visible"}
		part := target[sh.RID]
		s := &sheetConv{g: map[[2]int]*xCell{}, used: map[[2]int]bool{}}
		if err := s.read(z, part, sst.SI, st, dates, date1904); err != nil {
			doc.Text = "# " + sh.Name + "\n\n(no cells could be read: a chart or dialog sheet, or a damaged one)\n"
			docs = append(docs, doc)
			continue
		}
		rel := z.rels(part)
		var dg []*diagram
		pics, odd := 0, 0
		if p := rel["type:drawing"]; p != "" {
			dg, pics, odd = readDrawing(z, p)
		}
		doc.Media = takePictures(z, dg, sheetBase(doc))
		s.convert(sh.Name, dg)
		if p := rel["type:comments"]; p != "" {
			s.comments(z, p)
		}
		s.check(dg, odd)
		doc.Text, doc.Issues, doc.Pictures, doc.look = s.out.String(), s.issues, pics, s.look
		doc.LastRow, doc.LastCol = s.maxR, s.maxC
		for _, d := range dg {
			if len(d.edges) > 0 {
				doc.Diagrams++
			}
			doc.LastRow, doc.LastCol = max(doc.LastRow, d.r2), max(doc.LastCol, d.c2)
		}
		docs = append(docs, doc)
	}
	if len(docs) == 0 {
		return nil, errors.New("no sheet found")
	}
	return docs, nil
}

// takePictures reads the pictures of a sheet that Claude can look at, and
// names them.
func takePictures(z *zipDecoder, dg []*diagram, base string) []SheetPicture {
	var out []SheetPicture
	names := map[string]string{}
	for _, d := range dg {
		for _, s := range d.shapes {
			ext := strings.ToLower(path.Ext(s.media))
			if !s.pic || !pictureExt[ext] {
				continue
			}
			if names[s.media] == "" {
				rc, err := z.open(s.media)
				if err != nil {
					continue
				}
				b, err := io.ReadAll(io.LimitReader(rc, maxPicture+1))
				rc.Close()
				if err != nil || len(b) == 0 || len(b) > maxPicture || len(out) == maxPictures {
					continue
				}
				names[s.media] = fmt.Sprintf("%s-pic%d%s", base, len(out)+1, ext)
				out = append(out, SheetPicture{File: names[s.media], Row: s.r1, Data: b})
			}
			s.file = names[s.media]
		}
	}
	return out
}

// rels maps the relationship ids of a part to part names, and "type:<kind>"
// to the last part of that kind.
func (d *zipDecoder) rels(part string) map[string]string {
	var r struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	dir, base := path.Split(part)
	m := map[string]string{}
	name := dir + "_rels/" + base + ".rels"
	if d.files[name] == nil || d.decode(name, &r) != nil {
		return m
	}
	for _, x := range r.Rel {
		if x.Mode == "External" {
			continue
		}
		t := path.Join(dir, x.Target)
		if strings.HasPrefix(x.Target, "/") {
			t = x.Target[1:]
		}
		m[x.ID] = t
		m["type:"+path.Base(x.Type)] = t
	}
	return m
}

func (s *sheetConv) read(z *zipDecoder, part string, sst []xRich, st xStyles, dates map[int]string, date1904 bool) error {
	var sh struct {
		Rows []struct {
			R int `xml:"r,attr"`
			C []struct {
				Ref string `xml:"r,attr"`
				T   string `xml:"t,attr"`
				S   int    `xml:"s,attr"`
				V   string `xml:"v"`
				IS  xRich  `xml:"is"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
		Merges []struct {
			Ref string `xml:"ref,attr"`
		} `xml:"mergeCells>mergeCell"`
		Cols []struct {
			Min   int     `xml:"min,attr"`
			Max   int     `xml:"max,attr"`
			Width float64 `xml:"width,attr"`
		} `xml:"cols>col"`
		Page struct {
			Header string `xml:"oddHeader"`
			Footer string `xml:"oddFooter"`
		} `xml:"headerFooter"`
	}
	if err := z.decode(part, &sh); err != nil {
		return err
	}
	wide := map[float64]int{}
	for _, c := range sh.Cols {
		if wide[c.Width] += min(c.Max, 60) - c.Min + 1; wide[c.Width] > 20 {
			s.colUnits = c.Width * 1.25
		}
	}
	s.pageHead, s.pageFoot = oneLine(sh.Page.Header), oneLine(sh.Page.Footer)
	row := 0
	for _, r := range sh.Rows {
		row++
		if r.R > 0 {
			row = r.R
		}
		col := 0
		for _, c := range r.C {
			col++
			if rr, cc, ok := cellRef(c.Ref); ok {
				row, col = rr+1, cc+1
			}
			v := c.V
			switch c.T {
			case "s":
				v = ""
				if n, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && n >= 0 && n < len(sst) {
					v = sst[n].text()
				}
			case "inlineStr":
				v = c.IS.text()
			case "b":
				v = map[string]string{"0": "FALSE", "1": "TRUE"}[c.V]
			case "", "n":
				if kind := dates[c.S]; kind != "" && v != "" {
					v = excelDate(v, kind, date1904)
				}
			}
			x := &xCell{text: strings.Join(strings.Fields(v), " ")}
			s.style(x, c.S, st)
			s.g[[2]int{row, col}] = x
			if x.text != "" {
				s.maxR, s.maxC = max(s.maxR, row), max(s.maxC, col)
			}
		}
	}
	for _, m := range sh.Merges {
		a, b, ok := strings.Cut(m.Ref, ":")
		r1, c1, ok1 := cellRef(a)
		r2, c2, ok2 := cellRef(b)
		if !ok || !ok1 || !ok2 {
			continue
		}
		for r := r1 + 1; r <= min(r2+1, s.maxR); r++ {
			for c := c1 + 1; c <= min(c2+1, s.maxC+200); c++ {
				x := s.g[[2]int{r, c}]
				if x == nil {
					x = &xCell{}
					s.g[[2]int{r, c}] = x
				}
				x.merged, x.origR, x.orgC = true, r1+1, c1+1
			}
		}
	}
	return nil
}

func (s *sheetConv) style(x *xCell, id int, st xStyles) {
	if id < 0 || id >= len(st.XF) {
		return
	}
	xf := st.XF[id]
	if xf.Border >= 0 && xf.Border < len(st.Borders) {
		b := st.Borders[xf.Border]
		x.l, x.r, x.t, x.b = b.L.on(), b.R.on(), b.T.on(), b.B.on()
	}
	if xf.Fill >= 0 && xf.Fill < len(st.Fills) && st.Fills[xf.Fill].P.Type == "solid" {
		f := st.Fills[xf.Fill].P.FG
		rgb := strings.ToUpper(f.RGB)
		x.yellow, x.gray = strings.HasSuffix(rgb, "FFFF00"), f.Tint < -0.1 || isGrayRGB(rgb)
	}
	if x.text != "" && !strings.Contains(x.text, "~~") && xf.Font >= 0 && xf.Font < len(st.Fonts) && st.Fonts[xf.Font].Strike.on() {
		x.text = "~~" + x.text + "~~"
	}
}

func isGrayRGB(s string) bool {
	if len(s) != 8 {
		return false
	}
	a, b, c := s[2:4], s[4:6], s[6:8]
	return a == b && b == c && a < "F0" && a > "50"
}

var noCell = &xCell{}

func (s *sheetConv) at(r, c int) *xCell {
	if x := s.g[[2]int{r, c}]; x != nil {
		return x
	}
	return noCell
}

func sameMerge(a, b *xCell) bool {
	return a.merged && b.merged && a.origR == b.origR && a.orgC == b.orgC
}

// vline is true when a line runs on the left of the cell. A line may be kept
// in either of the two cells beside it.
func (s *sheetConv) vline(r, c int) bool {
	a, b := s.at(r, c-1), s.at(r, c)
	return (a.r || b.l) && !sameMerge(a, b)
}

func (s *sheetConv) hline(r, c int) bool {
	a, b := s.at(r-1, c), s.at(r, c)
	return (a.b || b.t) && !sameMerge(a, b)
}

// layout finds the printed line numbers in column A, the rows of the header
// block above them, and the right frame.
func (s *sheetConv) layout() {
	s.first, s.col0 = 1, 1
	count, top, bare, filled := map[int]int{}, map[int]int{}, map[int]int{}, 0
	for r := 1; r <= s.maxR; r++ {
		t := s.at(r, 1).text
		if t == "" {
			continue
		}
		filled++
		if n, err := strconv.Atoi(t); err == nil {
			if count[r-n]++; count[r-n] == 1 {
				top[r-n] = r
			}
			if rest, _, _ := s.text(r, 2, s.maxC, false); rest == "" {
				bare[r-n]++
			}
		}
	}
	for off, n := range count {
		// Not the No. column of a list: it is titled 行, or numbers empty rows too.
		titled := top[off] > 1 && xlLineTitle.MatchString(s.at(top[off]-1, 1).text)
		if n*10 >= filled*(8-4*btoi(titled)) && (titled && n >= 3 || n >= 10 && bare[off]*10 >= n) {
			s.lineNo, s.offset, s.col0, s.first = true, off, 2, max(1, top[off]-1)
		}
	}
	// where most rows have their next line right of the text
	right, best := map[int]int{}, 0
	for r := s.first; r <= s.maxR; r++ {
		for c := s.maxC; c < s.maxC+80; c++ {
			if s.vline(r, c+1) {
				right[c]++
				best = max(best, right[c])
				break
			}
		}
	}
	if 2*best > s.maxR-s.first+1 {
		for c, n := range right {
			if n == best { // more than half of the rows: only one can be
				s.maxC = c
				break
			}
		}
	}
}

var xlLineTitle = regexp.MustCompile(`^(行|行番号|行\s*(No|NO|no)\.?|Dòng|Line|Row)$`)

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *sheetConv) rows(a, b int) string {
	if s.lineNo {
		a, b = a-s.offset, b-s.offset
	}
	if a == b {
		return strconv.Itoa(a)
	}
	return fmt.Sprintf("%d-%d", a, b)
}

// text joins the cells of a row between two columns; f is the first column
// with text. take says the text goes into the output.
func (s *sheetConv) text(r, a, b int, take bool) (t string, yellow bool, f int) {
	var o []string
	for c := a; c <= b; c++ {
		x := s.at(r, c)
		if x.text == "" {
			continue
		}
		if f == 0 {
			f = c
		}
		o = append(o, x.text)
		yellow = yellow || x.yellow
		if take {
			s.used[[2]int{r, c}] = true
		}
	}
	return strings.Join(o, " "), yellow, f
}

func marked(t string, yellow bool) string {
	if yellow && t != "" {
		return changedMark + t
	}
	return t
}

func (s *sheetConv) convert(name string, dg []*diagram) {
	s.layout()
	fmt.Fprintf(&s.out, "# %s\n\n", name)
	if s.lineNo {
		fmt.Fprintf(&s.out, "> [n] is the line number printed in column A; Excel row = n + %d.\n", s.offset)
		var head []string
		for r := 1; r < s.first; r++ {
			var cells []string
			for c := 1; c <= s.maxC+80; c++ {
				if t, _, _ := s.text(r, c, c, true); t != "" {
					cells = append(cells, t)
				}
			}
			if len(cells)%2 != 0 {
				head = append(head, strings.Join(cells, " | "))
				continue
			}
			for i := 0; i < len(cells); i += 2 {
				head = append(head, cells[i]+" = "+cells[i+1])
			}
		}
		if len(head) > 0 {
			fmt.Fprintf(&s.out, "> Header block: %s\n", strings.Join(head, " / "))
		}
	} else {
		s.out.WriteString("> [n] is the Excel row.\n")
	}
	if s.pageHead != "" {
		s.out.WriteString("> Page header: " + s.pageHead + "\n")
	}
	if s.pageFoot != "" {
		s.out.WriteString("> Page footer: " + s.pageFoot + "\n")
	}
	s.out.WriteString("\n")
	s.body(dg)
}

func (s *sheetConv) cuts(r int) map[int]bool {
	m := map[int]bool{}
	for c := s.col0 + 1; c <= s.maxC; c++ {
		if s.vline(r, c) {
			m[c] = true
		}
	}
	return m
}

// overlap is how far two sets of column lines agree, 0 to 1.
func overlap(a, b map[int]bool) float64 {
	both, all := 0, len(b)
	for k := range a {
		if b[k] {
			both++
		} else {
			all++
		}
	}
	if all == 0 {
		return 1
	}
	return float64(both) / float64(all)
}

// para is a run of rows that hold one text.
type para struct {
	lines   []string
	a, b    int
	col     int
	yellow  bool
	heading bool
	apart   bool // texts that stand apart in one row
}

// apartMark stands between texts that stand apart in a row without a table.
const apartMark = " | "

type rowPart struct {
	col  int
	text string
}

var reItemNo = regexp.MustCompile(`^[(（]?[0-9０-９]{1,3}[.)．）]?$|^[①-⑳・※●■○-]$`)

// parts are the texts of a row outside a table that stand apart: the next one
// starts well behind the end of the one before.
func (s *sheetConv) parts(r int) []rowPart {
	var o []rowPart
	end := 0.0
	for c := s.col0; c <= s.maxC; c++ {
		t := s.at(r, c).text
		if t == "" {
			continue
		}
		at := float64(c)
		n := len(o)
		label := n > 0 && at >= end && strings.HasSuffix(strings.TrimRight(o[n-1].text, " \u3000"), "：")
		switch {
		case n > 0 && !label && (at < end+2 || reItemNo.MatchString(o[n-1].text)): // the latter: a number and its text
			o[n-1].text += " " + t
		default:
			o = append(o, rowPart{c, t})
		}
		end = at + textUnits(t)/s.unitsPerCol()
	}
	return o
}

// unitsPerCol is how many half-width characters a usual column takes.
func (s *sheetConv) unitsPerCol() float64 {
	if s.colUnits <= 0 {
		return 2.6
	}
	return s.colUnits
}

var (
	xlHeading = regexp.MustCompile(`^\s*[0-9０-９]+[.．]([0-9]+[.．]?)?\s*\S`)
	xlSub     = regexp.MustCompile(`^\s*[0-9０-９]+[.．][0-9]`)
	xlLoneNo  = regexp.MustCompile(`^[0-9０-９]+[.．]?$`)
	xlCircled = regexp.MustCompile(`^\s*[①-⑳]`)
)

func (s *sheetConv) flush(p *para) {
	if len(p.lines) == 0 {
		return
	}
	t := s.join(p.lines)
	s.blocks = append(s.blocks, xBlock{kind: 'p', a: p.a, b: p.b, col: p.col, text: marked(t, p.yellow)})
	lead := ""
	switch n := len([]rune(t)); {
	case p.heading && n < 60 && xlSub.MatchString(t):
		lead = "### "
	case p.heading && n < 60:
		lead = "## "
	case xlCircled.MatchString(t) && n < 40:
		lead = "#### "
	case p.col > s.col0+1:
		lead = strings.Repeat("  ", min((p.col-s.col0)/2, 4)) + "- "
	}
	if strings.HasPrefix(lead, "#") {
		fmt.Fprintf(&s.out, "\n%s%s [%s]\n\n", lead, marked(t, p.yellow), s.rows(p.a, p.b))
	} else {
		fmt.Fprintf(&s.out, "%s%s [%s]\n", lead, marked(t, p.yellow), s.rows(p.a, p.b))
	}
	*p = para{}
}

func (s *sheetConv) body(dg []*diagram) {
	// A drawing is printed where it starts. The cells below one with arrows
	// belong to the picture.
	inFlow := func(r int) bool {
		for _, d := range dg {
			if len(d.edges) > 0 && r >= d.r1 && r <= d.r2 {
				return true
			}
		}
		return false
	}
	var p para
	next := 0
	for r := s.first; r <= s.maxR; r++ {
		for next < len(dg) && dg[next].r1 <= r {
			s.flush(&p)
			s.drawing(dg[next])
			next++
		}
		if inFlow(r) {
			if t, _, _ := s.text(r, s.col0, s.maxC, true); t != "" {
				s.flush(&p)
				fmt.Fprintf(&s.out, "- cell text in the drawing [%s]: %s\n", s.rows(r, r), t)
			}
			continue
		}
		if e, bands := s.findTable(r, inFlow); len(bands) >= 2 {
			s.flush(&p)
			s.table(r, e, bands)
			r = e
			continue
		}
		t, y, f := s.text(r, s.col0, s.maxC, true)
		if t == "" {
			s.flush(&p)
			continue
		}
		apart := false
		if parts := s.parts(r); len(parts) > 1 {
			var o []string
			for _, q := range parts {
				o = append(o, q.text)
			}
			t, apart = strings.Join(o, apartMark), true
		}
		if n := len(p.lines); n > 0 && !apart && !p.apart && continues(p.lines[n-1], t) && !p.heading &&
			!(xlCircled.MatchString(p.lines[0]) && f > p.col) && !s.hline(r, f) {
			p.lines, p.b, p.yellow = append(p.lines, t), r, p.yellow || y
			continue
		}
		s.flush(&p)
		p = para{lines: []string{t}, a: r, b: r, col: f, yellow: y, apart: apart,
			heading: xlHeading.MatchString(t) && f <= s.col0+1 && !xlLoneNo.MatchString(s.at(r, f).text)}
	}
	s.flush(&p)
	for ; next < len(dg); next++ {
		s.drawing(dg[next])
	}
}

func (s *sheetConv) drawing(d *diagram) {
	t := d.markdown(s)
	s.out.WriteString(t)
	s.blocks = append(s.blocks, xBlock{kind: 'd', a: d.r1, b: d.r2, text: t, dg: d})
}

type xBand struct{ a, b int }

// findTable looks for a table that starts at row r: rows whose column lines
// agree. It gives the last row and the columns that hold text.
func (s *sheetConv) findTable(r int, inFlow func(int) bool) (int, []xBand) {
	k := s.cuts(r)
	if r < s.maxR && !inFlow(r+1) {
		// a header row without column lines on top of a table
		if n := s.cuts(r + 1); len(n) > 0 && overlap(k, n) < 0.5 {
			ok, cells := true, 0
			for c := s.col0; c <= s.maxC; c++ {
				if s.at(r, c).text == "" {
					continue
				}
				cells++
				ok = ok && (c == s.col0 || n[c])
			}
			if ok && cells >= 2 && cells >= len(n) && cells <= len(n)+1 {
				k = n
			}
		}
	}
	if len(k) == 0 {
		return r, nil
	}
	count := map[int]int{}
	for c := range k {
		count[c]++
	}
	e := r
	for e+1 <= s.maxR && !inFlow(e+1) {
		n := s.cuts(e + 1)
		most := map[int]bool{}
		for c, x := range count {
			if 2*x >= e-r+1 {
				most[c] = true
			}
		}
		if len(n) == 0 || overlap(most, n) < 0.5 {
			break
		}
		for c := range n {
			count[c]++
		}
		e++
	}
	var cs []int
	for c, x := range count {
		if 2*x > e-r+1 || k[c] {
			cs = append(cs, c)
		}
	}
	sort.Ints(cs)
	var bands []xBand
	a := s.col0
	for _, c := range append(cs, s.maxC+1) {
		if c > a {
			for q := r; q <= e; q++ {
				if t, _, _ := s.text(q, a, c-1, false); t != "" {
					bands = append(bands, xBand{a, c - 1})
					break
				}
			}
		}
		a = c
	}
	return e, bands
}

type xRecord struct {
	a, b   int
	cells  []string
	filled int
	gray   int
}

func (s *sheetConv) record(a, b int, bands []xBand) xRecord {
	rec := xRecord{a: a, b: b}
	for _, q := range bands {
		var ls []string
		y := false
		for r := a; r <= b; r++ {
			t, yy, f := s.text(r, q.a, q.b, true)
			// inside a merged area that starts above this record or left of
			// this column: the area's text holds here too
			if x := s.at(r, q.a); t == "" && x.merged && (r == a && x.origR < a || x.origR == r && x.orgC < q.a) {
				o := s.at(x.origR, x.orgC)
				t, yy = o.text, o.yellow
			}
			ls = append(ls, t)
			y = y || yy
			if f > 0 && s.at(r, f).gray {
				rec.gray++
			}
		}
		t := s.join(ls)
		if t != "" {
			rec.filled++
		}
		rec.cells = append(rec.cells, strings.ReplaceAll(marked(t, y), "|", "｜"))
	}
	return rec
}

func (s *sheetConv) table(r1, r2 int, bands []xBand) {
	// A record starts where at least half of the columns have a line above.
	var recs []xRecord
	add := func(a, b int) {
		rec := s.record(a, b, bands)
		if rec.filled == 0 {
			return
		}
		// a stray line inside a record: one cell, no key
		if n := len(recs); n > 1 && len(bands) > 3 && rec.filled == 1 && rec.cells[0] == "" {
			recs[n-1] = s.record(recs[n-1].a, b, bands)
			return
		}
		recs = append(recs, rec)
	}
	start := r1
	for r := r1 + 1; r <= r2; r++ {
		n := 0
		for _, b := range bands {
			h := 0
			for c := b.a; c <= b.b; c++ {
				if s.hline(r, c) {
					h++
				}
			}
			if 2*h > b.b-b.a+1 {
				n++
			}
		}
		if 2*n >= len(bands) {
			add(start, r-1)
			start = r
		}
	}
	add(start, r2)
	if len(recs) == 0 {
		return
	}
	head, body := make([]string, len(bands)), recs
	h := recs[0]
	goesOn := slices.Equal(bands, s.headBands) && xlLoneNo.MatchString(strings.TrimPrefix(h.cells[0], changedMark))
	if goesOn {
		head = s.head
	} else if len(recs) > 1 && (h.gray*2 >= h.filled || h.filled == len(bands) && len(bands) > 2) {
		body = recs[1:]
		s.headBands, s.head = bands, head
		for i, t := range h.cells {
			head[i] = strings.ReplaceAll(strings.ReplaceAll(t, "<br>", " "), changedMark, "")
		}
		if h.filled < len(bands) {
			s.note("[%s] a column has no title", s.rows(h.a, h.b))
		}
	} else if len(bands) > 2 && len(recs) > 1 {
		s.note("[%s] the table has no header row", s.rows(r1, r2))
	}
	bl := xBlock{kind: 't', a: r1, b: r2, bands: bands, head: head, recs: body}
	if len(body) < len(recs) {
		bl.headA, bl.headB = recs[0].a, recs[0].b
	}
	s.blocks = append(s.blocks, bl)
	fmt.Fprintf(&s.out, "\n| row | %s |\n|%s\n", strings.Join(head, " | "), strings.Repeat("---|", len(bands)+1))
	prev, had := 0, false
	for _, rec := range body {
		fmt.Fprintf(&s.out, "| %s | %s |\n", s.rows(rec.a, rec.b), strings.Join(rec.cells, " | "))
		n, err := strconv.Atoi(strings.TrimPrefix(rec.cells[0], changedMark))
		if err != nil {
			continue
		}
		if had && n != prev+1 && n != 1 {
			s.issue("[%s] No. jumps from %d to %d", s.rows(rec.a, rec.b), prev, n)
		}
		prev, had = n, true
	}
	s.out.WriteString("\n")
}

func (s *sheetConv) comments(z *zipDecoder, part string) {
	var c struct {
		C []struct {
			Ref string `xml:"ref,attr"`
			T   xRich  `xml:"text"`
		} `xml:"commentList>comment"`
	}
	if z.decode(part, &c) != nil {
		s.issue("the cell comments could not be read")
		return
	}
	for _, x := range c.C {
		fmt.Fprintf(&s.out, "\nComment on cell %s: %s\n", x.Ref, strings.Join(strings.Fields(x.T.text()), " "))
	}
}

// check is the first look at the result: every text of the sheet must be in
// it, and what was guessed is named.
func (s *sheetConv) check(dg []*diagram, odd int) {
	squeeze := strings.NewReplacer("<br>", "", " ", "", "\u3000", "", "\n", "", changedMark, "", "｜", "|", "~~", "").Replace
	out := squeeze(s.out.String())
	var lost []string
	for k, x := range s.g {
		if x.text == "" || s.lineNo && k[1] == 1 && k[0] >= s.first {
			continue
		}
		if !s.used[k] || !strings.Contains(out, squeeze(x.text)) {
			lost = append(lost, fmt.Sprintf("cell %s%d", colName(k[1]), k[0]))
		}
	}
	loose, guess, doubt := 0, 0, 0
	for _, d := range dg {
		for _, sh := range d.shapes {
			if !sh.pic && !strings.Contains(out, squeeze(sh.text)) && !strings.Contains(out, squeeze(slashed(sh.text))) {
				lost = append(lost, fmt.Sprintf("a shape near Excel row %d", sh.r1))
			}
		}
		loose += d.loose
		for _, e := range d.edges {
			if e.guessed {
				guess++
			}
			if e.unsure {
				doubt++
			}
		}
	}
	if len(lost) > 0 {
		sort.Strings(lost)
		s.issue("text missing from the result: %s", strings.Join(lost[:min(len(lost), 10)], ", "))
	}
	if loose > 0 {
		s.issue("%d line(s) or arrow(s) are not attached to a shape and are left out", loose)
	}
	if guess > 0 {
		s.issue("%d arrow(s) are not attached: their ends were taken from the nearest shape", guess)
	}
	if doubt > 0 {
		s.issue("%d arrow label(s) could belong to another arrow", doubt)
	}
	if odd > 0 {
		s.issue("%d chart(s) or SmartArt drawing(s) are not in the text", odd)
	}
	if n := len(s.guessedWords); n > 0 {
		s.note("a name may have been cut in two: %s", strings.Join(s.guessedWords[:min(n, 5)], "; "))
	}
}

func colName(i int) string {
	s := ""
	for i > 0 {
		i--
		s = string(rune('A'+i%26)) + s
		i /= 26
	}
	return s
}

// --- joining lines that were cut by hand -------------------------------------

const xlClosing = "。、）)」』】,.，．：；"

var (
	xlBullet   = regexp.MustCompile(`^\s*([(（]?[①-⑳]|[・●○◯※★☆＊＜<]|[(（]\d|\d+[.．)]\s*\S)`)
	xlParticle = regexp.MustCompile(`^[をにはがのとでへ]`)
	xlAside    = regexp.MustCompile(`^（[^）]*）。$`)
	xlLabel    = regexp.MustCompile(`^[^。、（]{1,12}[:：]`)
	xlEnds     = regexp.MustCompile(`(。|：|:|】|可能|不可|できる|できない|とする|しない|する|なる|です|ます|以上|[.;!?])\s*$`)
)

func unclosed(s string) bool {
	return strings.Count(s, "（")+strings.Count(s, "(") > strings.Count(s, "）")+strings.Count(s, ")") ||
		strings.Count(s, "「") > strings.Count(s, "」")
}

// continues is true when next looks like the rest of prev.
func continues(prev, next string) bool {
	prev, next = strings.TrimSpace(prev), strings.TrimSpace(next)
	if next == "" {
		return false
	}
	switch {
	case strings.ContainsRune(xlClosing, []rune(next)[0]), xlParticle.MatchString(next), xlAside.MatchString(next):
		return true
	case xlBullet.MatchString(next), xlLabel.MatchString(next) && !unclosed(prev), strings.HasSuffix(prev, "。"):
		return false
	case unclosed(prev):
		return true
	case strings.HasSuffix(prev, "）"), strings.HasSuffix(prev, ")"):
		return false
	}
	return !xlEnds.MatchString(prev)
}

func isCJK(r rune) bool { return r >= 0x2E80 && r != 0x3000 }

func isWordRune(r rune) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// glue joins two parts of a line: without a space next to Japanese or inside
// a technical name, with one between words.
func (s *sheetConv) glue(a, b string) string {
	x, y := []rune(a), []rune(b)
	if len(x) == 0 || len(y) == 0 {
		return a + b
	}
	p, q := x[len(x)-1], y[0]
	if isCJK(p) || isCJK(q) || strings.ContainsRune(xlClosing, q) {
		return a + b
	}
	if strings.ContainsRune("_-/(=~", p) && !(len(x) > 1 && x[len(x)-2] == ' ') {
		return a + b
	}
	fa, fb := strings.Fields(a), strings.Fields(b)
	if len(fa) > 0 && len(fb) > 0 && isWordRune(p) && q >= 'a' && q <= 'z' &&
		strings.Contains(fa[len(fa)-1], "_") && strings.Contains(fb[0], "_") {
		s.guessedWords = append(s.guessedWords, fa[len(fa)-1]+" "+fb[0])
	}
	return a + " " + b
}

func (s *sheetConv) join(lines []string) string {
	var o []string
	for _, l := range lines {
		if l == "" {
			continue
		}
		if k := len(o) - 1; k >= 0 && continues(o[k], l) {
			o[k] = s.glue(o[k], l)
		} else {
			o = append(o, l)
		}
	}
	return strings.Join(o, "<br>")
}
