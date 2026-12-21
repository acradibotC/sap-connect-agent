package hub

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Drawings of a written sheet. One whose text did not change moves with its
// rows. A flow whose elements or arrows changed is laid out new: one element
// below the other in its lanes, with the boxes, lines and notes of the
// template's flow as patterns. Arrows are glued to the boxes.

type flowNode struct {
	name, text string
	yellow     bool
	kind       string // decision, database or ""
	lanes      []string
	note       string
}

type flowArrow struct {
	from, to, label string
	both            bool
}

type flowText struct {
	lanes  []string
	nodes  []flowNode
	arrows []flowArrow
	others []string
	bad    []string // lines that are not understood
}

var (
	reNode  = regexp.MustCompile(`^- (` + changedMark + `?)\[(.+?)\](?: \{(\w+)\})?((?: \((?:column|inside): .*\))?)(?: \{(\w+)\})?$`)
	reArrow = regexp.MustCompile(`^- (?:\[(.+?)\]|\(picture.*?\)) (→|↔|←|—)(?: \((.*?)\))?(?: \{ends guessed\})? (?:\[(.+)\]|\(picture.*\))$`)
	reOther = regexp.MustCompile(`^- \[-?[\d-]+\] (.*)$`)
)

func parseFlow(text string) flowText {
	var f flowText
	part := ""
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimRight(l, " ")
		switch {
		case strings.HasPrefix(l, "Columns (lanes): "):
			for _, x := range strings.Split(strings.TrimPrefix(l, "Columns (lanes): "), " | ") {
				f.lanes = append(f.lanes, strings.TrimSpace(x))
			}
		case l == "Elements:", l == "Arrows:", l == "Other text in the drawing:":
			part = l
		case part == "Elements:" && strings.HasPrefix(l, "  - ") && len(f.nodes) > 0:
			n := &f.nodes[len(f.nodes)-1]
			if t, ok := strings.CutPrefix(l, "  - explained: "); ok {
				n.note = t
			} else if t, ok := strings.CutPrefix(l, "  - full text: "); ok {
				n.text = t
			}
		case part == "Elements:":
			if m := reNode.FindStringSubmatch(l); m != nil {
				n := flowNode{name: m[2], text: strings.ReplaceAll(m[2], " / ", keptSlash), yellow: m[1] != "", kind: m[3] + m[5]}
				if c, ok := strings.CutPrefix(strings.TrimSpace(m[4]), "(column: "); ok {
					n.lanes = strings.Split(strings.TrimSuffix(c, ")"), " + ")
				}
				f.nodes = append(f.nodes, n)
			} else if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "- (picture") {
				f.bad = append(f.bad, "not an element (write - [name] (column: ...) {decision}): "+l)
			}
		case part == "Arrows:":
			if m := reArrow.FindStringSubmatch(l); m != nil {
				a := flowArrow{from: m[1], to: m[4], label: strings.TrimSuffix(m[3], " ?"), both: m[2] == "↔"}
				if m[2] == "←" {
					a.from, a.to = a.to, a.from
				}
				f.arrows = append(f.arrows, a)
			} else if strings.TrimSpace(l) != "" {
				f.bad = append(f.bad, "not an arrow (write - [from] → (label) [to]): "+l)
			}
		case part == "Other text in the drawing:":
			if m := reOther.FindStringSubmatch(l); m != nil {
				f.others = append(f.others, m[1])
			}
		}
	}
	return f
}

// --- the anchors of the template ---------------------------------------------------

var reAnchor = regexp.MustCompile(`(?s)<(?:\w+:)?(twoCellAnchor|oneCellAnchor|absoluteAnchor)[ >].*?</(?:\w+:)?(?:twoCellAnchor|oneCellAnchor|absoluteAnchor)>`)

func anchorRanges(x string) [][2]int {
	var out [][2]int
	for _, m := range reAnchor.FindAllStringIndex(x, -1) {
		out = append(out, [2]int{m[0], m[1]})
	}
	return out
}

func (s *tSheet) anchor(i int) string {
	if i < 0 || i >= len(s.anchors) {
		return ""
	}
	return s.drawXML[s.anchors[i][0]:s.anchors[i][1]]
}

var (
	reFromTo = regexp.MustCompile(`(?s)<xdr:(from|to)><xdr:col>(\d+)</xdr:col><xdr:colOff>(-?\d+)</xdr:colOff><xdr:row>(\d+)</xdr:row><xdr:rowOff>(-?\d+)</xdr:rowOff></xdr:(?:from|to)>`)
	reOffX   = regexp.MustCompile(`<a:off x="(-?\d+)" y="(-?\d+)"/>`)
	reExt    = regexp.MustCompile(`<a:ext cx="(\d+)" cy="(\d+)"/>`)
	reNVID   = regexp.MustCompile(`(<xdr:cNvPr )id="(\d+)"`)
	reEndID  = regexp.MustCompile(`(<a:(?:stCxn|endCxn) )id="(\d+)"`)
	reGUID   = regexp.MustCompile(`(?s)<a:extLst><a:ext uri="\{FF2B5EF4[^"]*">.*?</a:ext></a:extLst>`)
	reLine   = regexp.MustCompile(`(?s)<a:ln[ >].*?</a:ln>`)
	reTxBody = regexp.MustCompile(`(?s)<xdr:txBody>.*?</xdr:txBody>`)
	reBodyPr = regexp.MustCompile(`(?s)<a:bodyPr(?:[^>]*/>|.*?</a:bodyPr>)`)
	rePara   = regexp.MustCompile(`(?s)<a:p>.*?</a:p>`)
	rePPr    = regexp.MustCompile(`(?s)<a:pPr(?:[^>]*/>|.*?</a:pPr>)`)
	reRPr    = regexp.MustCompile(`(?s)<a:rPr(?:[^>]*/>|.*?</a:rPr>)`)
	reFill   = regexp.MustCompile(`(?s)(</a:prstGeom>)(?:<a:noFill/>|<a:solidFill>.*?</a:solidFill>|<a:gradFill.*?</a:gradFill>)?`)
	reSize   = regexp.MustCompile(`<a:rPr[^>]* sz="(\d+)"`)
)

// scale is how many EMU a unit of column width takes, from the shapes: Excel
// keeps both their column and their distance from the edge.
func (s *tSheet) scale() float64 {
	var v []float64
	for i := range s.anchors {
		a := s.anchor(i)
		f, o := reFromTo.FindStringSubmatch(a), reOffX.FindStringSubmatch(a)
		if f == nil || o == nil {
			continue
		}
		col := int(atof(f[2], 0))
		if w := s.span(1, col); col >= 5 && w > 0 {
			v = append(v, (atof(o[1], 0)-atof(f[3], 0))/w)
		}
	}
	if len(v) == 0 {
		return 7 * 9525 // a digit of the usual font has 7 pixels
	}
	sort.Float64s(v)
	return v[len(v)/2]
}

func (s *tSheet) rowTop(r int) float64 {
	y := 0.0
	for i := 1; i < r; i++ {
		y += s.row(i).ht * 12700
	}
	return y
}

func (w *sheetWriter) outTop(r int) float64 {
	y := 0.0
	for i := 0; i < r-1 && i < len(w.rows); i++ {
		y += w.s.row(w.rows[i].src).ht * 12700
	}
	return y
}

type placed struct {
	d   *diagram
	row int
	n   int // how often this diagram was placed before
}

// drawing puts a drawing at the current row.
func (w *sheetWriter) drawing(tb xBlock, in inBlock) error {
	d := tb.dg
	body := func(t string) string { _, b, _ := strings.Cut(t, "\n"); return oneLine(b) }
	tpl := strings.TrimLeft(tb.text, "\n")
	row := len(w.rows) + 1
	if body(tpl) == body(in.text) {
		if tb.ownsRows() {
			w.copyRows(tb.a, tb.b)
		}
		w.place(d, row)
		w.rep.Kept++
		return nil
	}
	w.rep.Changed++
	f := parseFlow(in.text)
	if len(f.arrows) == 0 || len(d.edges) == 0 {
		if len(f.arrows) > 0 {
			return fmt.Errorf("[%s]: the drawing of the template has no arrows to take the look from", in.ref)
		}
		if tb.ownsRows() {
			w.copyRows(tb.a, tb.b)
		}
		w.place(d, row)
		w.retext(d, f)
		return nil
	}
	for _, a := range f.arrows {
		if a.from == "" || a.to == "" {
			w.note("[%s] the drawing has pictures: it is kept as in the template, change it by hand", in.ref)
			w.copyRows(tb.a, tb.b)
			w.place(d, row)
			return nil
		}
	}
	return w.flow(tb, f, row)
}

func (w *sheetWriter) place(d *diagram, row int) {
	n := 0
	for _, p := range w.placed {
		if p.d == d {
			n++
		}
	}
	w.placed = append(w.placed, placed{d, row, n})
}

// retext changes the texts of a drawing without arrows, one for one.
func (w *sheetWriter) retext(d *diagram, f flowText) {
	var free []*shape
	for _, s := range d.shapes {
		if s.text != "" && !s.pic {
			free = append(free, s)
		}
	}
	if len(free) != len(f.others) {
		w.note("a drawing has %d texts, the template's %d: it is kept as it was", len(f.others), len(free))
		return
	}
	for i, s := range free {
		if t := strings.TrimPrefix(f.others[i], changedMark); !sameText(slashed(s.text), t) {
			w.newText[s.anchor] = t
		}
	}
}

func shapeText(raw, text string) string {
	body := reTxBody.FindString(raw)
	if body == "" {
		return raw
	}
	p := rePara.FindString(body)
	ppr, rpr := rePPr.FindString(p), reRPr.FindString(p)
	if rpr == "" {
		rpr = reRPr.FindString(body)
	}
	var b strings.Builder
	b.WriteString("<xdr:txBody>" + reBodyPr.FindString(body) + "<a:lstStyle/>")
	for _, l := range strings.Split(text, " / ") {
		b.WriteString("<a:p>" + ppr + "<a:r>" + rpr + "<a:t>" + escapeText(strings.ReplaceAll(strings.TrimSpace(l), keptSlash, " / ")) + "</a:t></a:r></a:p>")
	}
	b.WriteString("</xdr:txBody>")
	i := strings.Index(raw, body)
	return raw[:i] + b.String() + raw[i+len(body):]
}

// moved gives an anchor of the template at another row.
func (w *sheetWriter) moved(raw string, rows int, dy float64, ids int) string {
	raw = reFromTo.ReplaceAllStringFunc(raw, func(m string) string {
		p := reFromTo.FindStringSubmatch(m)
		r, _ := strconv.Atoi(p[4])
		return fmt.Sprintf("<xdr:%s><xdr:col>%s</xdr:col><xdr:colOff>%s</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>%s</xdr:rowOff></xdr:%s>", p[1], p[2], p[3], max(0, r+rows), p[5], p[1])
	})
	if o := reOffX.FindStringSubmatchIndex(raw); o != nil { // the first one places the whole
		y := atof(raw[o[4]:o[5]], 0) + dy
		raw = raw[:o[4]] + strconv.FormatFloat(math.Max(0, math.Round(y)), 'f', 0, 64) + raw[o[5]:]
	}
	if ids > 0 {
		add := func(re *regexp.Regexp) {
			raw = re.ReplaceAllStringFunc(raw, func(m string) string {
				p := re.FindStringSubmatch(m)
				n, _ := strconv.Atoi(p[2])
				return p[1] + `id="` + strconv.Itoa(n+ids) + `"`
			})
		}
		add(reNVID)
		add(reEndID)
	}
	return raw
}

func (w *sheetWriter) drawingXML() string {
	s := w.s
	if len(s.anchors) == 0 {
		return s.drawXML
	}
	owner := map[int]*diagram{}
	for _, d := range s.diagrams {
		for _, x := range d.shapes {
			owner[x.anchor] = d
		}
		for _, e := range d.edges {
			owner[e.anchor] = d
		}
	}
	copied := map[int]int{} // template row -> first row it was copied to
	for i, o := range w.rows {
		if _, ok := copied[o.src]; !ok && o.cells == nil {
			copied[o.src] = i + 1
		}
	}
	var out strings.Builder
	at := func(from, to int, ids int, i int) {
		raw := s.anchor(i)
		if t, ok := w.newText[i]; ok {
			raw = shapeText(raw, t)
		}
		out.WriteString(w.moved(w.uncolour(raw), to-from, w.outTop(to)-s.rowTop(from), ids))
	}
	for i := range s.anchors {
		if owner[i] != nil {
			continue
		}
		m := reFromTo.FindStringSubmatch(s.anchor(i))
		if m == nil {
			out.WriteString(s.anchor(i))
			continue
		}
		r, _ := strconv.Atoi(m[4])
		if to, ok := copied[r+1]; ok {
			at(r+1, to, 0, i)
		}
	}
	for _, p := range w.placed {
		row := p.row
		if to, ok := copied[p.d.r1]; ok && len(p.d.edges) == 0 && p.n == 0 {
			row = to
		}
		for i := range s.anchors {
			if owner[i] == p.d {
				at(p.d.r1, row, p.n*20000, i)
			}
		}
	}
	for _, a := range w.drawn {
		out.WriteString(a)
	}
	first, last := s.anchors[0][0], s.anchors[len(s.anchors)-1][1]
	return s.drawXML[:first] + out.String() + s.drawXML[last:]
}

// --- a flow laid out new --------------------------------------------------------------

type box struct {
	flowNode
	id         int
	x, y, w, h float64
	l0, l1     int // lanes
}

func ex(b *box) float64 { return b.x + b.w }

func (b *box) cx() float64 { return b.x + b.w/2 }

// keptSlash stands for " / " in a name; elsewhere that parts lines.
const keptSlash = "\ue000"

// textHeight is how high a text is in a shape of this width.
func textHeight(text string, width, pt float64) float64 {
	n := 0
	for _, l := range strings.Split(text, " / ") {
		n += len(cutLines(strings.TrimSpace(l), math.Max(4, width/(pt*12700/2)*0.94)))
	}
	return float64(n)*pt*12700*1.32 + 90000
}

func fontPt(raw string) float64 {
	if m := reSize.FindStringSubmatch(raw); m != nil {
		return atof(m[1], 900) / 100
	}
	return 9
}

func (w *sheetWriter) cellAt(x, y float64, base int) (col int, colOff float64, row int, rowOff float64) {
	x, y = math.Max(0, x), math.Max(0, y)
	for col = 0; col < 400; col++ {
		cw := w.s.width(col+1) * w.s.pxPerWidth
		if x < cw {
			break
		}
		x -= cw
	}
	row = base - 1
	y -= w.outTop(base)
	for y >= 0 {
		h := w.s.defH * 12700
		if row < len(w.rows) {
			h = w.s.row(w.rows[row].src).ht * 12700
		}
		if y < h {
			break
		}
		y -= h
		row++
	}
	return col, x, row, math.Max(0, y)
}

func (w *sheetWriter) wrapAnchor(inner string, x, y, cx, cy float64, base int) string {
	c1, o1, r1, p1 := w.cellAt(x, y, base)
	c2, o2, r2, p2 := w.cellAt(x+cx, y+cy, base)
	pt := func(n string, c int, co float64, r int, ro float64) string {
		return fmt.Sprintf("<xdr:%s><xdr:col>%d</xdr:col><xdr:colOff>%.0f</xdr:colOff><xdr:row>%d</xdr:row><xdr:rowOff>%.0f</xdr:rowOff></xdr:%s>", n, c, co, r, ro, n)
	}
	return `<xdr:twoCellAnchor>` + pt("from", c1, o1, r1, p1) + pt("to", c2, o2, r2, p2) + inner + "<xdr:clientData/></xdr:twoCellAnchor>"
}

var reSp = regexp.MustCompile(`(?s)<xdr:sp[ >].*?</xdr:sp>`)

// shape draws a shape like the pattern at another place, with another text.
func (w *sheetWriter) shape(pattern *shape, text string, yellow bool, fill string, x, y, cx, cy float64, base int) int {
	w.nextID++
	raw := reGUID.ReplaceAllString(reSp.FindString(w.s.anchor(pattern.anchor)), "")
	raw = reNVID.ReplaceAllString(raw, `${1}id="`+strconv.Itoa(w.nextID)+`"`)
	raw = replaceFirst(raw, reOffX, fmt.Sprintf(`<a:off x="%.0f" y="%.0f"/>`, x, y))
	raw = replaceFirst(raw, reExt, fmt.Sprintf(`<a:ext cx="%.0f" cy="%.0f"/>`, cx, cy))
	if text != "" {
		raw = shapeText(raw, text)
	}
	if yellow {
		fill = "FFFF00"
	}
	if c := fill; c != "" {
		raw = reFill.ReplaceAllString(raw, "${1}"+`<a:solidFill><a:srgbClr val="`+c+`"/></a:solidFill>`)
	}
	w.drawn = append(w.drawn, w.wrapAnchor(w.uncolour(raw), x, y, cx, cy, base))
	return w.nextID
}

var reOwnFill = regexp.MustCompile(`(?s)</a:prstGeom><a:solidFill><a:srgbClr val="([0-9A-Fa-f]{6})"`)

var reYellow = regexp.MustCompile(`(?s)(</a:prstGeom><a:solidFill><a:srgbClr val=")FFFF00"`)

// uncolour takes the yellow off a shape when the text marks nothing.
func (w *sheetWriter) uncolour(raw string) string {
	if !w.plain {
		return raw
	}
	return reYellow.ReplaceAllString(raw, `${1}FFFFFF"`)
}

// plainLabel is a label where the template has none to copy: a text without a
// frame, in the font of its boxes.
func (w *sheetWriter) plainLabel(step *shape, text string, x, y, cx, cy float64, base int) {
	w.nextID++
	rpr := reRPr.FindString(reTxBody.FindString(w.s.anchor(step.anchor)))
	w.drawn = append(w.drawn, w.wrapAnchor(fmt.Sprintf(`<xdr:sp macro="" textlink=""><xdr:nvSpPr><xdr:cNvPr id="%d" name="Label %d"/><xdr:cNvSpPr txBox="1"/></xdr:nvSpPr><xdr:spPr><a:xfrm><a:off x="%.0f" y="%.0f"/><a:ext cx="%.0f" cy="%.0f"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:ln><a:noFill/></a:ln></xdr:spPr><xdr:txBody><a:bodyPr wrap="none" lIns="18000" tIns="18000" rIns="18000" bIns="18000" anchor="ctr"/><a:lstStyle/><a:p><a:pPr algn="ctr"/><a:r>%s<a:t>%s</a:t></a:r></a:p></xdr:txBody></xdr:sp>`,
		w.nextID, w.nextID, x, y, cx, cy, rpr, escapeText(text)), x, y, cx, cy, base))
}

func replaceFirst(s string, re *regexp.Regexp, by string) string {
	if m := re.FindStringIndex(s); m != nil {
		return s[:m[0]] + by + s[m[1]:]
	}
	return s
}

// patterns are the shapes of the template's flow to copy the look from.
type patterns struct {
	lanes, frames      []*shape
	step, decision, db *shape
	note, label, other *shape
	fill               string // of a box that is not yellow
	line               string
}

func (w *sheetWriter) patterns(d *diagram) patterns {
	var p patterns
	p.lanes = d.lanes()
	isLane := map[*shape]bool{}
	for _, l := range p.lanes {
		isLane[l] = true
	}
	labels := map[string]bool{}
	for _, e := range d.edges {
		labels[strings.TrimSuffix(e.label, " ?")] = e.label != ""
	}
	pick := func(at **shape, s *shape, better bool) {
		if *at == nil || better {
			*at = s
		}
	}
	for _, s := range d.shapes {
		n := len([]rune(s.text))
		switch {
		case s.pic || isLane[s]:
		case s.node && (s.geom == "diamond" || s.geom == "flowChartDecision"):
			pick(&p.decision, s, false)
		case s.node && (s.geom == "can" || s.geom == "flowChartMagneticDisk"):
			pick(&p.db, s, false)
		case s.node && s.text != "":
			pick(&p.step, s, n < len([]rune(p.stepText())) && n > 1)
		case s.text == "" && p.lanes != nil && s.h > 3*p.lanes[0].h:
			p.frames = append(p.frames, s)
		case labels[oneLine(s.text)] && n < 30:
			pick(&p.label, s, false)
		case s.text != "" && stepNumber(s.text) != "":
			pick(&p.note, s, false)
		case s.text != "":
			pick(&p.other, s, false)
		}
	}
	for _, s := range d.shapes {
		if s.node && !s.yellow && !s.pic && p.fill == "" {
			if m := reOwnFill.FindStringSubmatch(w.s.anchor(s.anchor)); m != nil {
				p.fill = m[1]
			}
		}
	}
	for _, x := range []**shape{&p.decision, &p.db, &p.note, &p.other} {
		if *x == nil {
			*x = p.step
		}
	}
	for _, e := range d.edges {
		if l := reLine.FindString(w.s.anchor(e.anchor)); l != "" && e.fwd && !e.back {
			p.line = l
			break
		}
	}
	if p.line == "" {
		p.line = `<a:ln w="9525"><a:solidFill><a:srgbClr val="000000"/></a:solidFill><a:tailEnd type="triangle"/></a:ln>`
	}
	return p
}

func (p patterns) stepText() string {
	if p.step == nil {
		return ""
	}
	return p.step.text
}

func (w *sheetWriter) flow(tb xBlock, f flowText, row int) error {
	d := tb.dg
	p := w.patterns(d)
	if p.step == nil {
		return fmt.Errorf("[%s]: the flow of the template has no box to take the look from", w.s.conv.rows(d.r1, d.r2))
	}
	if len(f.lanes) > 0 && len(f.lanes) != len(p.lanes) {
		if len(p.lanes) < 2 || len(f.lanes) < 2 {
			return fmt.Errorf("[%s]: the flow of the template has no columns to take the look from", w.s.conv.rows(d.r1, d.r2))
		}
		p.lanes, p.frames = spread(p.lanes, p.frames, len(f.lanes))
	}
	by := map[string]*box{}
	var boxes []*box
	for _, n := range f.nodes {
		if by[n.name] != nil {
			return fmt.Errorf("two elements of a flow are called [%s]", n.name)
		}
		b := &box{flowNode: n}
		by[n.name] = b
		boxes = append(boxes, b)
	}
	bad := f.bad
	for _, a := range f.arrows {
		for _, n := range []string{a.from, a.to} {
			if by[n] == nil {
				bad = append(bad, fmt.Sprintf("an arrow names [%s], which is not among the elements", n))
			}
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("the flow [%s]: %s", w.s.conv.rows(d.r1, d.r2), strings.Join(bad, "\n  "))
	}
	// the room: that of the template's drawing, moved to this row
	x0, x1 := math.Inf(1), 0.0
	for _, s := range d.shapes {
		x0, x1 = math.Min(x0, s.x), math.Max(x1, s.x+s.w)
	}
	base := math.Inf(1) // where its first row starts, in the coordinates of the shapes
	for _, s := range d.shapes {
		if m := reFromTo.FindStringSubmatch(w.s.anchor(s.anchor)); m != nil && int(atof(m[4], -1)) == d.r1-1 {
			base = math.Min(base, s.y-atof(m[5], 0))
		}
	}
	if math.IsInf(base, 1) {
		base = w.s.rowTop(d.r1)
	}
	top := math.Inf(1)
	for _, s := range d.shapes {
		top = math.Min(top, s.y-base)
	}
	y := math.Max(0, top)
	const gap = 260000
	var err error
	if len(f.lanes) > 0 {
		y += p.lanes[0].h + gap
		err = w.inLanes(f, p, boxes, y)
	} else {
		w.inLayers(f, p, boxes, x0, x1, y+gap/2)
	}
	if err != nil {
		return err
	}
	end := y
	for _, b := range boxes {
		end = math.Max(end, b.y+b.h)
		if b.note != "" && len(f.lanes) > 0 {
			end = math.Max(end, b.y+textHeight(b.note, p.note.w-90000, fontPt(w.s.anchor(p.note.anchor))))
		}
	}
	end += gap / 2
	otherAt := end
	for _, t := range f.others {
		end += textHeight(strings.TrimPrefix(t, changedMark), p.other.w-90000, fontPt(w.s.anchor(p.other.anchor))) + gap/4
	}
	end += gap / 2

	// rows like the first empty one of the template's drawing
	src := d.r1
	for r := d.r1; r <= d.r2; r++ {
		if w.firstText(r) == 0 {
			src = r
			break
		}
	}
	n := int(math.Ceil((end + 100000) / (w.s.row(src).ht * 12700)))
	for i := 0; i < n; i++ {
		w.rows = append(w.rows, outRow{src: src, cells: w.blank(src)})
	}
	y0 := w.outTop(row)

	for i, l := range f.lanes {
		t := p.lanes[i]
		var body *shape
		for _, b := range p.frames {
			if math.Abs(b.x-t.x) < 1e5 && math.Abs(b.w-t.w) < 1e5 {
				body = b
			}
		}
		if body != nil {
			w.shape(body, "", false, "", body.x, y0+math.Max(0, top)+t.h, body.w, end-math.Max(0, top)-t.h, row)
		}
		w.shape(t, l, false, "", t.x, y0+math.Max(0, top), t.w, t.h, row)
	}
	pattern := func(b *box) *shape {
		switch b.kind {
		case "decision":
			return p.decision
		case "database":
			return p.db
		}
		return p.step
	}
	for _, b := range boxes {
		b.y += y0
		fill := ""
		if pattern(b).yellow {
			if fill = p.fill; fill == "" {
				fill = "FFFFFF"
			}
		}
		b.id = w.shape(pattern(b), b.text, b.yellow, fill, b.x, b.y, b.w, b.h, row)
		if b.note != "" && len(f.lanes) > 0 {
			t := p.note
			w.shape(t, b.note, false, "", t.x, b.y, t.w, textHeight(b.note, t.w-90000, fontPt(w.s.anchor(t.anchor))), row)
		}
	}
	w.arrows(f, p, boxes, by, row)
	oy := y0 + otherAt
	for _, t := range f.others {
		text := strings.TrimPrefix(t, changedMark)
		h := textHeight(text, p.other.w-90000, fontPt(w.s.anchor(p.other.anchor)))
		w.shape(p.other, text, false, "", p.other.x, oy, p.other.w, h, row)
		oy += h + gap/4
	}
	return nil
}

// spread makes n columns of the template's: the last one, for the text, stays,
// the others share the width.
func spread(lanes, frames []*shape, n int) (l, f []*shape) {
	last := lanes[len(lanes)-1]
	x0 := lanes[0].x
	each := (last.x - x0) / float64(n-1)
	body := func(of *shape) *shape {
		for _, b := range frames {
			if math.Abs(b.x-of.x) < 1e5 && math.Abs(b.w-of.w) < 1e5 {
				return b
			}
		}
		return nil
	}
	for i := 0; i < n; i++ {
		t := last
		if i < n-1 {
			t = lanes[min(i, len(lanes)-2)]
		}
		c := *t
		b := body(t)
		if i < n-1 {
			c.x, c.w = x0+each*float64(i), each
		}
		l = append(l, &c)
		if b != nil {
			d := *b
			d.x, d.w = c.x, c.w
			f = append(f, &d)
		}
	}
	return l, f
}

func (w *sheetWriter) inLanes(f flowText, p patterns, boxes []*box, y float64) error {
	at := map[string]int{}
	for i, l := range f.lanes {
		at[l] = i
	}
	const gap = 300000
	for _, b := range boxes {
		if len(b.lanes) == 0 {
			return fmt.Errorf("[%s]: say in which column it stands: (column: ...)", b.name)
		}
		b.l0, b.l1 = len(p.lanes), -1
		for _, l := range b.lanes {
			i, ok := at[strings.TrimSpace(l)]
			if !ok {
				return fmt.Errorf("[%s] stands in %q, which is not a column of the flow", b.name, l)
			}
			b.l0, b.l1 = min(b.l0, i), max(b.l1, i)
		}
		l, r := p.lanes[b.l0].x, p.lanes[b.l1].x+p.lanes[b.l1].w
		pad := math.Max(0.1*(r-l), math.Min(150000, 0.2*(r-l))) // room for an arrow beside the box
		b.x, b.w = l+pad, r-l-2*pad
		b.h = w.boxHeight(p, b)
		b.y = y
		slot := b.h + gap
		if b.note != "" {
			slot = math.Max(slot, textHeight(b.note, p.note.w-90000, fontPt(w.s.anchor(p.note.anchor)))+60000)
		}
		y += slot
	}
	return nil
}

func (w *sheetWriter) boxHeight(p patterns, b *box) float64 {
	pt := fontPt(w.s.anchor(p.step.anchor))
	switch b.kind {
	case "decision":
		return math.Max(p.decision.h, 2*textHeight(b.text, b.w/2, pt))
	case "database":
		return math.Max(p.db.h, textHeight(b.text, b.w-90000, pt)*1.3)
	}
	h := textHeight(b.text, b.w-90000, pt)
	if strings.Contains(p.step.text, "\n") {
		return h
	}
	return math.Max(p.step.h, h)
}

// inLayers is for a flow without columns: what follows stands below.
func (w *sheetWriter) inLayers(f flowText, p patterns, boxes []*box, x0, x1, y float64) {
	order := map[string]int{}
	for i, b := range boxes {
		order[b.name] = i
	}
	layer := map[string]int{}
	for range boxes {
		for _, a := range f.arrows {
			if order[a.from] < order[a.to] {
				layer[a.to] = max(layer[a.to], layer[a.from]+1)
			}
		}
	}
	rows := map[int][]*box{}
	last := 0
	for _, b := range boxes {
		rows[layer[b.name]] = append(rows[layer[b.name]], b)
		last = max(last, layer[b.name])
	}
	for l := 0; l <= last; l++ {
		n := float64(len(rows[l]))
		if n == 0 {
			continue
		}
		cell, high := (x1-x0)/n, 0.0
		for i, b := range rows[l] {
			b.w = math.Min(cell*0.86, (x1-x0)*0.7)
			b.h = w.boxHeight(p, b)
			b.x = x0 + cell*(float64(i)+.5) - b.w/2
			b.y = y
			high = math.Max(high, b.h)
		}
		y += high + 380000
	}
}

// arrows glues the connectors: down from box to box, sideways out of a box
// with several ways, round the side when something stands between or when the
// way goes back up.
func (w *sheetWriter) arrows(f flowText, p patterns, boxes []*box, by map[string]*box, row int) {
	free := func(x, y1, y2 float64, a, b *box) bool {
		for _, q := range boxes {
			if q != a && q != b && x > q.x-40000 && x < q.x+q.w+40000 && q.y < y2 && q.y+q.h > y1 {
				return false
			}
		}
		return true
	}
	round := 0
	below := func(s, t *box) bool { return t.y >= s.y+s.h }
	across := func(s, t *box) bool { // out of the side and down into the top
		tx := t.cx()
		return below(s, t) && (tx > s.x+s.w || tx < s.x) && free(tx, s.y+s.h/2, t.y, s, t)
	}
	down := func(s, t *box) bool { return below(s, t) && free(s.cx(), s.y+s.h, t.y, s, t) }
	aligned := func(s, t *box) bool { return math.Abs(s.cx()-t.cx()) < 20000 }
	// the boxes that an arrow leaves round the right side: no other one there
	right := map[*box]bool{}
	for _, a := range f.arrows {
		s, t := by[a.from], by[a.to]
		if below(s, t) && !across(s, t) && !down(s, t) {
			right[s] = true
		}
	}
	taken := map[*box]bool{} // the way down is in use
	for _, a := range f.arrows {
		if s, t := by[a.from], by[a.to]; aligned(s, t) && down(s, t) {
			taken[s] = true
		}
	}
	for _, a := range f.arrows {
		s, t := by[a.from], by[a.to]
		var lx, ly float64 // the label
		beside := false
		sx, sy, tx, ty := s.cx(), s.y+s.h, t.cx(), t.y
		sideways := across(s, t)
		if sideways && tx > sx && right[s] && !taken[s] && down(s, t) {
			sideways = false
			taken[s] = true
		}
		switch {
		case aligned(s, t) && down(s, t):
			w.connect(p.line, a, s, t, 2, 0, "straightConnector1", sx, sy, tx, ty, 0, "", row)
			lx, ly = sx+60000, sy+40000
		case sideways:
			side, ex := 3, s.x+s.w
			lx = ex + 60000
			if tx < sx {
				side, ex = 1, s.x
				lx = ex - 60000
			}
			ly = s.y + s.h/2 - 1
			w.connect(p.line, a, s, t, side, 0, "bentConnector2", ex, s.y+s.h/2, tx, ty, 0, "", row)
		case !aligned(s, t) && down(s, t):
			adj := 50000.0
			if h := ty - sy; h > 400000 {
				adj = (h - 130000) / h * 100000
			}
			w.connect(p.line, a, s, t, 2, 0, "bentConnector3", sx, sy, tx, ty, adj, "down", row)
			lx, ly, beside = tx+60000, ty, true // where it comes in: two of them leave at one point
		default: // round the side
			round++
			out := 90000 + 45000*float64((round-1)%3)
			side, ex, ux := 3, s.x+s.w, t.x+t.w
			if t.y < s.y {
				side, ex, ux = 1, s.x, t.x
			}
			if len(f.lanes) > 0 { // within its column
				room := 0.0
				if l := p.lanes[max(s.l1, t.l1)]; side == 3 {
					room = l.x + l.w - math.Max(ex, ux)
				} else {
					room = math.Min(ex, ux) - p.lanes[min(s.l0, t.l0)].x
				}
				out = math.Max(40000, room*[]float64{0.7, 0.45, 0.85}[(round-1)%3])
			}
			w.connect(p.line, a, s, t, side, side, "bentConnector3", ex, s.y+s.h/2, ux, t.y+t.h/2, out, "side", row)
			lx, ly = ex-60000, t.y-40000 // beside the way, where it comes in
			if t.y < s.y {
				lx, ly = ex+30000, s.y-40000
			}
			if side == 3 && (s.kind == "decision" || len(f.lanes) == 0) {
				lx, ly = ex+60000, s.y+s.h/2-1
			}
		}
		if a.label != "" {
			pt := fontPt(w.s.anchor(p.step.anchor))
			lh := pt*12700*1.32 + 60000
			if p.label != nil {
				pt, lh = fontPt(w.s.anchor(p.label.anchor)), p.label.h
			}
			lw := textUnits(a.label)*pt*12700/2 + 110000
			switch {
			case beside:
				if ly -= lh + 15000; tx < sx { // clear of the box below
					lx -= lw + 120000
				}
			case ly == t.y-40000:
				lx -= lw
				ly -= lh
			case lx < s.x:
				lx -= lw
				ly -= lh
			case ly < s.y+s.h:
				ly -= lh
			}
			if ly+lh > s.y+s.h/2-2 && ly+lh < s.y+s.h/2+2 {
				ly -= 20000 // off the line
			}
			if p.label != nil {
				w.shape(p.label, a.label, false, "", lx, ly, lw, lh, row)
			} else {
				w.plainLabel(p.step, a.label, lx, ly, lw, lh, row)
			}
		}
	}
}

// connect writes one connector. How a bent one is turned and mirrored says
// where it runs; Excel does not route it again when it opens the file.
func (w *sheetWriter) connect(line string, a flowArrow, s, t *box, si, ti int, geom string, sx, sy, tx, ty, adj float64, way string, row int) {
	w.nextID++
	x, y, cx, cy := math.Min(sx, tx), math.Min(sy, ty), math.Abs(tx-sx), math.Abs(ty-sy)
	attr := ""
	av := "<a:avLst/>"
	bx, by, bw, bh := x, y, cx, cy // where it is seen: the anchor of a turned shape too
	switch way {
	case "down": // down, across, down
		av = fmt.Sprintf(`<a:avLst><a:gd name="adj1" fmla="val %.0f"/></a:avLst>`, adj)
		mx, my := x+cx/2, y+cy/2
		x, y, cx, cy = mx-cy/2, my-cx/2, cy, cx
		attr = ` rot="5400000"`
		if tx > sx {
			attr = ` rot="16200000" flipH="1"`
		}
	case "side": // out, up or down, in on the same side
		cx = math.Max(cx, 19050) // two pixels: with none Excel draws a straight line
		bw = cx
		reach := adj // beyond the box that stands out further
		if si == 3 {
			reach += math.Max(0, tx-sx)
		} else {
			reach += math.Max(0, sx-tx)
		}
		if (si == 3) == (tx >= sx) {
			av = fmt.Sprintf(`<a:avLst><a:gd name="adj1" fmla="val %.0f"/></a:avLst>`, reach/cx*100000)
		} else {
			av = fmt.Sprintf(`<a:avLst><a:gd name="adj1" fmla="val %.0f"/></a:avLst>`, -reach/cx*100000)
		}
		if tx < sx {
			attr += ` flipH="1"`
		}
		if ty < sy {
			attr += ` flipV="1"`
		}
	default:
		if tx < sx {
			attr += ` flipH="1"`
		}
	}
	if a.both {
		line = regexp.MustCompile(`<a:headEnd[^>]*/>`).ReplaceAllString(line, "")
		if i := strings.Index(line, "<a:tailEnd"); i >= 0 {
			line = line[:i] + `<a:headEnd type="triangle"/>` + line[i:]
		}
	}
	inner := fmt.Sprintf(`<xdr:cxnSp macro=""><xdr:nvCxnSpPr><xdr:cNvPr id="%d" name="Connector %d"/><xdr:cNvCxnSpPr><a:stCxn id="%d" idx="%d"/><a:endCxn id="%d" idx="%d"/></xdr:cNvCxnSpPr></xdr:nvCxnSpPr><xdr:spPr><a:xfrm%s><a:off x="%.0f" y="%.0f"/><a:ext cx="%.0f" cy="%.0f"/></a:xfrm><a:prstGeom prst="%s">%s</a:prstGeom>%s</xdr:spPr></xdr:cxnSp>`,
		w.nextID, w.nextID, s.id, si, t.id, ti, attr, x, y, cx, cy, geom, av, line)
	w.drawn = append(w.drawn, w.wrapAnchor(inner, bx, by, bw, bh, row))
}
