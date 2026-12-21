package hub

import (
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// The shapes of a sheet: boxes, the arrows between them, their labels, the
// swimlanes or frames they stand in.

type xPoint struct {
	X float64 `xml:"x,attr"`
	Y float64 `xml:"y,attr"`
}

type xSize struct {
	X float64 `xml:"cx,attr"`
	Y float64 `xml:"cy,attr"`
}

type xFrame struct {
	FlipH string `xml:"flipH,attr"`
	FlipV string `xml:"flipV,attr"`
	Rot   string `xml:"rot,attr"`
	Off   xPoint `xml:"off"`
	Ext   xSize  `xml:"ext"`
	ChOff xPoint `xml:"chOff"`
	ChExt xSize  `xml:"chExt"`
}

type xID struct {
	ID int `xml:"id,attr"`
}

type xEnd struct {
	ID  int `xml:"id,attr"`
	Idx int `xml:"idx,attr"`
}

type xAttr struct {
	Val  string `xml:"val,attr"`
	Prst string `xml:"prst,attr"`
	Type string `xml:"type,attr"`
}

func (v xAttr) on() bool { return v.Type != "" && v.Type != "none" }

type xNode struct {
	Sp []struct {
		ID   xID    `xml:"nvSpPr>cNvPr"`
		X    xFrame `xml:"spPr>xfrm"`
		Geom xAttr  `xml:"spPr>prstGeom"`
		Fill xAttr  `xml:"spPr>solidFill>srgbClr"`
		Head xAttr  `xml:"spPr>ln>headEnd"`
		Tail xAttr  `xml:"spPr>ln>tailEnd"`
		P    []struct {
			In []struct {
				XMLName xml.Name
				T       string `xml:"t"`
			} `xml:",any"`
		} `xml:"txBody>p"`
	} `xml:"sp"`
	Pic []struct {
		ID   xID    `xml:"nvPicPr>cNvPr"`
		X    xFrame `xml:"spPr>xfrm"`
		Blip struct {
			Embed string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships embed,attr"`
		} `xml:"blipFill>blip"`
	} `xml:"pic"`
	Cxn []struct {
		S    *xEnd  `xml:"nvCxnSpPr>cNvCxnSpPr>stCxn"`
		E    *xEnd  `xml:"nvCxnSpPr>cNvCxnSpPr>endCxn"`
		X    xFrame `xml:"spPr>xfrm"`
		Geom xAttr  `xml:"spPr>prstGeom"`
		Head xAttr  `xml:"spPr>ln>headEnd"`
		Tail xAttr  `xml:"spPr>ln>tailEnd"`
	} `xml:"cxnSp"`
	Frame []struct{} `xml:"graphicFrame"`
	Grp   []xGroup   `xml:"grpSp"`
	Alt   []struct {
		Choice []xNode `xml:"Choice"`
	} `xml:"AlternateContent"`
}

type xGroup struct {
	X xFrame `xml:"grpSpPr>xfrm"`
	xNode
}

type xAnchor struct {
	From struct {
		Col int `xml:"col"`
		Row int `xml:"row"`
	} `xml:"from"`
	To *struct {
		Col int `xml:"col"`
		Row int `xml:"row"`
	} `xml:"to"`
	Ext xSize `xml:"ext"`
	xNode
}

type shape struct {
	id         int
	anchor     int // its place among the anchors of the drawing
	r1, r2, c2 int
	x, y, w, h float64
	text, geom string
	pic, node  bool // node: an arrow starts or ends here
	yellow     bool
	media      string // the part that holds a picture
	file       string // its name beside the sheet's text
}

type edge struct {
	anchor    int
	a, b      *shape
	ia, ib    int // connection sites
	back, fwd bool
	straight  bool
	guessed   bool // an end was taken from the nearest shape
	label     string
	unsure    bool // the label stands near another arrow too
}

type diagram struct {
	r1, r2, c2 int
	shapes     []*shape
	edges      []*edge
	loose      int
}

type connector struct {
	e      *edge
	s, t   *xEnd
	p, q   [2]float64 // its two ends
	usable bool
	row    int
}

type drawingReader struct {
	shapes []*shape
	lines  []connector
	odd    int
}

// place says where a node stands: its rows, and inside a group how the
// group's own coordinates map to the sheet.
type place struct {
	anchor         int
	r1, r2, c2     int
	kx, ky, dx, dy float64
	top, height    float64 // of the outermost group
}

func (k place) frame(f xFrame) (x, y, w, h float64) {
	return f.Off.X*k.kx + k.dx, f.Off.Y*k.ky + k.dy, f.Ext.X * k.kx, f.Ext.Y * k.ky
}

func (d *drawingReader) add(s *shape, f xFrame, k place) {
	s.x, s.y, s.w, s.h = k.frame(f)
	s.r1, s.r2, s.c2, s.anchor = k.r1, k.r2, k.c2, k.anchor
	if k.height > 0 {
		at := func(y float64) int {
			return k.r1 + int(math.Max(0, math.Min(1, (y-k.top)/k.height))*float64(k.r2-k.r1))
		}
		s.r1, s.r2 = at(s.y), at(s.y+s.h)
	}
	d.shapes = append(d.shapes, s)
}

func (d *drawingReader) line(f xFrame, geom string, head, tail xAttr, from, to *xEnd, k place) {
	x, y, w, h := k.frame(f)
	p, q := [2]float64{x, y}, [2]float64{x + w, y + h}
	if f.FlipH == "1" || f.FlipH == "true" {
		p[0], q[0] = q[0], p[0]
	}
	if f.FlipV == "1" || f.FlipV == "true" {
		p[1], q[1] = q[1], p[1]
	}
	d.lines = append(d.lines, connector{
		e: &edge{anchor: k.anchor, back: head.on(), fwd: tail.on(), straight: strings.HasPrefix(geom, "straight") || geom == "line"},
		s: from, t: to, p: p, q: q, usable: f.Rot == "" || f.Rot == "0", row: k.r1})
}

func (d *drawingReader) walk(n xNode, k place) {
	for _, x := range n.Sp {
		if g := x.Geom.Prst; g == "line" || strings.Contains(g, "Connector") { // a line kept as a shape
			d.line(x.X, g, x.Head, x.Tail, nil, nil, k)
			continue
		}
		var ls []string
		for _, p := range x.P {
			l := ""
			for _, in := range p.In {
				switch in.XMLName.Local {
				case "r", "fld":
					l += in.T
				case "br":
					l += "\n"
				}
			}
			ls = append(ls, l)
		}
		d.add(&shape{id: x.ID.ID, geom: x.Geom.Prst, text: strings.TrimSpace(strings.Join(ls, "\n")),
			yellow: strings.EqualFold(x.Fill.Val, "FFFF00")}, x.X, k)
	}
	for _, x := range n.Pic {
		d.add(&shape{id: x.ID.ID, pic: true, media: x.Blip.Embed}, x.X, k)
	}
	for _, x := range n.Cxn {
		d.line(x.X, x.Geom.Prst, x.Head, x.Tail, x.S, x.E, k)
	}
	d.odd += len(n.Frame)
	for _, g := range n.Grp {
		kx, ky := 1.0, 1.0
		if g.X.ChExt.X > 0 && g.X.ChExt.Y > 0 {
			kx, ky = g.X.Ext.X/g.X.ChExt.X, g.X.Ext.Y/g.X.ChExt.Y
		}
		in := k
		in.kx, in.ky = k.kx*kx, k.ky*ky
		in.dx = (g.X.Off.X-g.X.ChOff.X*kx)*k.kx + k.dx
		in.dy = (g.X.Off.Y-g.X.ChOff.Y*ky)*k.ky + k.dy
		if k.height == 0 {
			_, in.top, _, in.height = k.frame(g.X)
		}
		d.walk(g.xNode, in)
	}
	for _, a := range n.Alt {
		if len(a.Choice) > 0 {
			d.walk(a.Choice[0], k)
		}
	}
}

// readDrawing gives the diagrams of a sheet from top to bottom, the number of
// pictures, and the number of charts and other parts it cannot read.
func readDrawing(z *zipDecoder, part string) (out []*diagram, pics, odd int) {
	rc, err := z.open(part)
	if err != nil {
		return nil, 0, 1
	}
	defer rc.Close()
	var d drawingReader
	dec := xml.NewDecoder(rc)
	n := -1
	for {
		t, err := dec.Token()
		if err != nil {
			break
		}
		el, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch el.Name.Local {
		case "Fallback":
			_ = dec.Skip()
		case "twoCellAnchor", "oneCellAnchor", "absoluteAnchor":
			n++
			var a xAnchor
			if dec.DecodeElement(&a, &el) != nil {
				d.odd++
				continue
			}
			k := place{anchor: n, r1: a.From.Row + 1, c2: a.From.Col + 1, kx: 1, ky: 1}
			if a.To != nil {
				k.r2, k.c2 = a.To.Row+1, a.To.Col+1
			} else {
				k.r2 = k.r1 + int(a.Ext.Y/171450) // rows of 13.5 points
			}
			k.r2 = max(k.r1, k.r2)
			d.walk(a.xNode, k)
		}
	}
	parts := z.rels(part)
	byID := map[int]*shape{}
	for _, s := range d.shapes {
		byID[s.id] = s
		if s.pic {
			pics++
			s.media = parts[s.media]
		}
	}
	var edges []*edge
	var loose []int
	for _, l := range d.lines {
		e := l.e
		if l.s != nil {
			e.a, e.ia = byID[l.s.ID], l.s.Idx
		}
		if l.t != nil {
			e.b, e.ib = byID[l.t.ID], l.t.Idx
		}
		if (e.a == nil || e.b == nil) && l.usable {
			e.guessed, e.straight = true, true
			if e.a == nil {
				e.a = nearest(d.shapes, l.p, e.b)
			}
			if e.b == nil {
				e.b = nearest(d.shapes, l.q, e.a)
			}
		}
		if e.a == nil || e.b == nil || e.a == e.b {
			loose = append(loose, l.row)
			continue
		}
		e.a.node, e.b.node = true, true
		edges = append(edges, e)
	}
	return splitDiagrams(d.shapes, edges, loose), pics, d.odd
}

// nearest is the shape whose outline passes closest to a point, if any does.
func nearest(shapes []*shape, p [2]float64, not *shape) *shape {
	var best *shape
	bd := 2.2e5 // about 6 mm
	for _, s := range shapes {
		if s == not || s.text == "" && !s.pic {
			continue
		}
		dx := math.Max(0, math.Max(s.x-p[0], p[0]-s.x-s.w))
		dy := math.Max(0, math.Max(s.y-p[1], p[1]-s.y-s.h))
		q := math.Hypot(dx, dy)
		if q == 0 { // inside: how deep
			q = math.Min(math.Min(p[0]-s.x, s.x+s.w-p[0]), math.Min(p[1]-s.y, s.y+s.h-p[1]))
		}
		if q < bd {
			bd, best = q, s
		}
	}
	return best
}

// splitDiagrams groups the shapes: what overlaps in height or is connected by
// an arrow is one diagram.
func splitDiagrams(shapes []*shape, edges []*edge, loose []int) []*diagram {
	sort.SliceStable(shapes, func(i, j int) bool {
		if shapes[i].r1 != shapes[j].r1 {
			return shapes[i].r1 < shapes[j].r1
		}
		return shapes[i].x < shapes[j].x
	})
	var o []*diagram
	of := map[*shape]*diagram{}
	join := func(d *diagram, s *shape) {
		d.shapes = append(d.shapes, s)
		d.r2, d.c2 = max(d.r2, s.r2), max(d.c2, s.c2)
		of[s] = d
	}
	for _, s := range shapes {
		if k := len(o) - 1; k >= 0 && s.r1 <= o[k].r2 {
			join(o[k], s)
			continue
		}
		o = append(o, &diagram{r1: s.r1})
		join(o[len(o)-1], s)
	}
	for _, e := range edges {
		i, j := -1, -1
		for k, d := range o {
			if d == of[e.a] {
				i = k
			}
			if d == of[e.b] {
				j = k
			}
		}
		if i == j {
			continue
		}
		if i > j {
			i, j = j, i
		}
		for k := i + 1; k <= j; k++ {
			for _, s := range o[k].shapes {
				join(o[i], s)
			}
		}
		o = append(o[:i+1], o[j+1:]...)
	}
	for _, e := range edges {
		of[e.a].edges = append(of[e.a].edges, e)
	}
	// lane titles that stand right above a flow belong to it
	for i := 0; i+1 < len(o); i++ {
		if a, b := o[i], o[i+1]; len(a.edges) == 0 && len(b.edges) > 0 && b.r1-a.r2 <= 5 && a.lanes() != nil {
			for _, s := range b.shapes {
				join(a, s)
			}
			a.edges = b.edges
			o = append(o[:i+1], o[i+2:]...)
		}
	}
	var keep []*diagram
	for _, d := range o {
		full := len(d.edges) > 0
		for _, s := range d.shapes {
			full = full || s.text != "" || s.pic
		}
		if full {
			keep = append(keep, d)
		}
	}
	for _, r := range loose {
		for i := len(keep) - 1; i >= 0; i-- {
			if keep[i].r1 <= r || i == 0 {
				keep[i].loose++
				break
			}
		}
	}
	return keep
}

// --- geometry -----------------------------------------------------------------

// side is where an arrow meets a shape: 0 top, 1 left, 2 bottom, 3 right.
func (s *shape) side(i int) (x, y float64, vertical bool) {
	switch i {
	case 0:
		return s.x + s.w/2, s.y, true
	case 1:
		return s.x, s.y + s.h/2, false
	case 2:
		return s.x + s.w/2, s.y + s.h, true
	}
	return s.x + s.w, s.y + s.h/2, false
}

func (e *edge) path() [][2]float64 {
	if e.guessed {
		return [][2]float64{{e.a.x + e.a.w/2, e.a.y + e.a.h/2}, {e.b.x + e.b.w/2, e.b.y + e.b.h/2}}
	}
	ax, ay, av := e.a.side(e.ia)
	bx, by, bv := e.b.side(e.ib)
	p := [][2]float64{{ax, ay}}
	switch {
	case e.straight:
	case av && bv:
		m := (ay + by) / 2
		p = append(p, [2]float64{ax, m}, [2]float64{bx, m})
	case av:
		p = append(p, [2]float64{ax, by})
	case bv:
		p = append(p, [2]float64{bx, ay})
	default:
		m := (ax + bx) / 2
		if e.ia == e.ib {
			m = math.Max(ax, bx) + 1e5
			if e.ia == 1 {
				m = math.Min(ax, bx) - 1e5
			}
		}
		p = append(p, [2]float64{m, ay}, [2]float64{m, by})
	}
	return append(p, [2]float64{bx, by})
}

// distance is from the middle of a label to the line.
func (e *edge) distance(s *shape) float64 {
	best := math.Inf(1)
	p := e.path()
	for i := 0; i+1 < len(p); i++ {
		for n := 0; n <= 50; n++ {
			t := float64(n) / 50
			x := p[i][0] + (p[i+1][0]-p[i][0])*t
			y := p[i][1] + (p[i+1][1]-p[i][1])*t
			best = math.Min(best, math.Hypot(s.x+s.w/2-x, s.y+s.h/2-y))
		}
	}
	return best
}

func (s *shape) around(o *shape) bool {
	const slack = 1e5
	return s != o && s.x <= o.x+slack && s.y <= o.y+slack && s.x+s.w >= o.x+o.w-slack && s.y+s.h >= o.y+o.h-slack
}

// holds is true for a frame drawn around other elements.
func (d *diagram) holds(s *shape) bool {
	for _, q := range d.shapes {
		if q == s || !q.node && !q.pic {
			continue
		}
		if x, y := q.x+q.w/2, q.y+q.h/2; x > s.x && x < s.x+s.w && y > s.y && y < s.y+s.h {
			return true
		}
	}
	return s.w*s.h > 3e12
}

// --- as text --------------------------------------------------------------------

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func slashed(s string) string { return strings.ReplaceAll(s, "\n", " / ") }

var xlStep = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)[\s\x{3000}]+\D|^\s*(\d+\.\d+)\D`)

func stepNumber(t string) string {
	if m := xlStep.FindStringSubmatch(t); m != nil {
		return m[1] + m[2]
	}
	return ""
}

// lanes are the titles of a swimlane chart: three or more boxes side by side,
// of one height, without a gap.
func (d *diagram) lanes() []*shape {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e5 }
	for _, a := range d.shapes {
		if a.text == "" || a.node {
			continue
		}
		var g []*shape
		for _, b := range d.shapes {
			if b.text != "" && !b.node && near(a.y, b.y) && near(a.h, b.h) {
				g = append(g, b)
			}
		}
		if len(g) < 3 {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return g[i].x < g[j].x })
		ok := true
		for i := 0; i+1 < len(g); i++ {
			ok = ok && near(g[i].x+g[i].w, g[i+1].x)
		}
		if ok {
			return g
		}
	}
	return nil
}

// frames names the frames drawn around other elements: by their own text, or
// by a caption that stands at their top.
func (d *diagram) frames() map[*shape]string {
	m := map[*shape]string{}
	for _, f := range d.shapes {
		if f.pic || f.node && f.text == "" || !d.holds(f) {
			continue
		}
		if f.text != "" {
			m[f] = oneLine(f.text)
			continue
		}
		for _, t := range d.shapes {
			if t.text != "" && !t.node && !t.pic && len([]rune(t.text)) < 60 && f.around(t) && t.y+t.h <= f.y+f.h/2 {
				m[f] = oneLine(t.text)
				break
			}
		}
	}
	return m
}

func (d *diagram) markdown(sc *sheetConv) string {
	var o strings.Builder
	fmt.Fprintf(&o, "\n### Drawing [%s]\n\n", sc.rows(d.r1, d.r2))
	used := map[*shape]bool{}
	var lanes []*shape
	if len(d.edges) > 0 {
		lanes = d.lanes()
	}
	var frames map[*shape]string
	if lanes != nil {
		var n []string
		for _, l := range lanes {
			used[l] = true
			n = append(n, oneLine(l.text))
		}
		fmt.Fprintf(&o, "Columns (lanes): %s\n\n", strings.Join(n, " | "))
	} else {
		frames = d.frames()
	}
	tag := d.label(used)
	name := func(s *shape) string {
		at := sc.rows(s.r1, s.r1)
		if s.pic {
			if s.file != "" {
				at += ", file " + s.file
			}
			return "(picture" + tag[s] + " at row " + at + ")"
		}
		t := oneLine(s.text)
		if len([]rune(t)) > 40 {
			t = oneLine(strings.Split(s.text, "\n")[0]) + "…"
		}
		if t == "" {
			t = "shape without text at row " + at
		}
		return "[" + t + "]"
	}
	notes := map[string]*shape{}
	for _, s := range d.shapes {
		if n := stepNumber(s.text); n != "" && !s.node && !used[s] && strings.Contains(s.text, "\n") {
			notes[n] = s
		}
	}
	first := true
	for _, s := range d.shapes {
		if !s.node && !s.pic {
			continue
		}
		if first {
			o.WriteString("Elements:\n")
			first = false
		}
		o.WriteString("- " + marked(name(s), s.yellow))
		var in []string
		for _, l := range lanes {
			if math.Min(s.x+s.w, l.x+l.w)-math.Max(s.x, l.x) > .15*s.w {
				in = append(in, oneLine(l.text))
			}
		}
		if len(in) > 0 {
			o.WriteString(" (column: " + strings.Join(in, " + ") + ")")
		}
		var frame *shape
		for _, f := range d.shapes {
			if frames[f] != "" && f.around(s) && (frame == nil || f.w*f.h < frame.w*frame.h) {
				frame = f
			}
		}
		if frame != nil {
			o.WriteString(" (inside: " + frames[frame] + ")")
		}
		switch s.geom {
		case "diamond", "flowChartDecision":
			o.WriteString(" {decision}")
		case "flowChartMagneticDisk", "can":
			o.WriteString(" {database}")
		}
		o.WriteString("\n")
		if n := notes[stepNumber(s.text)]; n != nil && !s.pic {
			used[n] = true
			o.WriteString("  - explained: " + slashed(n.text) + "\n")
		}
		if !s.pic && len([]rune(oneLine(s.text))) > 40 {
			o.WriteString("  - full text: " + slashed(s.text) + "\n")
		}
	}
	if len(d.edges) > 0 {
		o.WriteString("\nArrows:\n")
		sort.SliceStable(d.edges, func(i, j int) bool {
			a, b := d.edges[i], d.edges[j]
			if a.a.y != b.a.y {
				return a.a.y < b.a.y
			}
			return a.b.y < b.b.y
		})
	}
	for _, e := range d.edges {
		arrow := "→"
		switch {
		case e.back && e.fwd:
			arrow = "↔"
		case e.back:
			arrow = "←"
		case !e.fwd:
			arrow = "—"
		}
		if e.label != "" {
			arrow += " (" + e.label
			if e.unsure {
				arrow += " ?"
			}
			arrow += ")"
		}
		if e.guessed {
			arrow += " {ends guessed}"
		}
		fmt.Fprintf(&o, "- %s %s %s\n", name(e.a), arrow, name(e.b))
	}
	first = true
	for _, s := range d.shapes {
		if s.text == "" || s.node || s.pic || used[s] {
			continue
		}
		if first {
			o.WriteString("\nOther text in the drawing:\n")
			first = false
		}
		fmt.Fprintf(&o, "- [%s] %s\n", sc.rows(s.r1, s.r1), marked(slashed(s.text), s.yellow))
	}
	o.WriteString("\n")
	return o.String()
}

// label gives short texts to the arrow they stand at, the closest pair first,
// and a lone ① to the picture beside it (returned as " ①").
func (d *diagram) label(used map[*shape]bool) map[*shape]string {
	tag := map[*shape]string{}
	type pair struct {
		s *shape
		e *edge
		d float64
	}
	var ps []pair
	for _, s := range d.shapes {
		if s.text == "" || s.node || used[s] || len([]rune(s.text)) > 30 || d.holds(s) {
			continue
		}
		if len([]rune(s.text)) == 1 && xlCircled.MatchString(s.text) {
			var best *shape
			bd := 1e6
			for _, p := range d.shapes {
				if !p.pic {
					continue
				}
				dx := math.Max(0, math.Max(p.x-s.x-s.w, s.x-p.x-p.w))
				dy := math.Max(0, math.Max(p.y-s.y-s.h, s.y-p.y-p.h))
				if q := math.Hypot(dx, dy); q < bd {
					bd, best = q, p
				}
			}
			if best != nil {
				tag[best] += " " + s.text
				used[s] = true
			}
			continue
		}
		for _, e := range d.edges {
			if q := e.distance(s); q < 8e5 {
				ps = append(ps, pair{s, e, q})
			}
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].d < ps[j].d })
	for _, p := range ps {
		if used[p.s] || p.e.label != "" {
			continue
		}
		p.e.label, used[p.s] = oneLine(p.s.text), true
		for _, q := range ps {
			p.e.unsure = p.e.unsure || q.s == p.s && q.e != p.e && q.d < 1.6*p.d
		}
	}
	return tag
}
