package hub

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// The preview shows more than text: images and PDFs as they are, a workbook
// or a CSV file as a grid, a Word or PowerPoint file as Markdown made from its
// text. Everything is read here, inside the project folder, and capped.

const (
	maxMediaBytes = 15 << 20 // an image or a PDF goes to the page whole
	maxDocBytes   = 30 << 20 // a workbook, CSV, Word or PowerPoint file read here
	maxSheetRows  = 3000
	maxSheetCols  = 256
	maxSheetCells = 200_000 // over all sheets of one workbook
)

// Notes say why a file is not shown, or not in full; the page words them.
const (
	noteTooLarge   = "tooLarge"
	noteOldOffice  = "oldOffice"
	noteUnreadable = "unreadable"
)

// sheetGrid is one sheet: its rows of cell text, trailing empty rows and
// columns left out, and its merged areas.
type sheetGrid struct {
	Name   string      `json:"name"`
	Hidden bool        `json:"hidden,omitempty"`
	Rows   [][]string  `json:"rows"`
	Merges []mergeArea `json:"merges,omitempty"`
	Cut    bool        `json:"cut,omitempty"` // rows or columns past the caps are not here
}

// mergeArea is a merged block of cells, zero-based.
type mergeArea struct {
	Row     int `json:"r"`
	Col     int `json:"c"`
	RowSpan int `json:"rs"`
	ColSpan int `json:"cs"`
}

var imageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".bmp": "image/bmp", ".webp": "image/webp", ".svg": "image/svg+xml", ".ico": "image/x-icon",
}

// previewSpecial handles the files that are not shown as text. ok is false
// for any other file. A file it cannot read comes back as binary with a note,
// not as an error, so the page still shows its name and size.
func previewSpecial(full, rel string, size int64) (filePreview, bool, error) {
	ext := strings.ToLower(filepath.Ext(full))
	out := filePreview{Path: strings.ReplaceAll(rel, "\\", "/"), Size: size}
	unreadable := func(err error) (filePreview, bool, error) {
		out.Kind, out.Binary, out.Note, out.Text = "binary", true, noteUnreadable, err.Error()
		return out, true, nil
	}
	tooLarge := func() (filePreview, bool, error) {
		out.Kind, out.Binary, out.Note = "binary", true, noteTooLarge
		return out, true, nil
	}
	switch {
	case imageTypes[ext] != "" || ext == ".pdf":
		if size > maxMediaBytes {
			return tooLarge()
		}
		b, err := os.ReadFile(full)
		if err != nil {
			return filePreview{}, false, err
		}
		mime, kind := imageTypes[ext], "image"
		if ext == ".pdf" {
			mime, kind = "application/pdf", "pdf"
		}
		out.Kind, out.DataURL = kind, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(b)
		return out, true, nil
	case ext == ".xlsx" || ext == ".xlsm" || ext == ".csv" || ext == ".tsv" || ext == ".docx" || ext == ".pptx":
		if size > maxDocBytes {
			return tooLarge()
		}
		b, err := os.ReadFile(full)
		if err != nil {
			return filePreview{}, false, err
		}
		switch ext {
		case ".xlsx", ".xlsm":
			sheets, err := XLSXSheets(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				return unreadable(err)
			}
			out.Kind, out.Sheets = "sheet", sheets
		case ".csv", ".tsv":
			g, err := delimitedSheet(b, filepath.Base(full), ext == ".tsv")
			if err != nil {
				return unreadable(err)
			}
			out.Kind, out.Sheets = "sheet", []sheetGrid{g}
		case ".docx":
			md, err := DOCXMarkdown(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				return unreadable(err)
			}
			out.Kind, out.Text = "document", md
		case ".pptx":
			md, err := PPTXMarkdown(bytes.NewReader(b), int64(len(b)))
			if err != nil {
				return unreadable(err)
			}
			out.Kind, out.Text = "document", md
		}
		return out, true, nil
	case ext == ".xls" || ext == ".doc" || ext == ".ppt":
		out.Kind, out.Binary, out.Note = "binary", true, noteOldOffice
		return out, true, nil
	}
	return out, false, nil
}

// delimitedSheet reads a CSV (or, with tab, TSV) file as one sheet. A file
// that is not UTF-8 is read as Shift_JIS, what Excel writes on a Japanese
// Windows.
func delimitedSheet(b []byte, name string, tab bool) (sheetGrid, error) {
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(b) {
		d, err := japanese.ShiftJIS.NewDecoder().Bytes(b)
		if err != nil {
			return sheetGrid{}, errors.New("neither UTF-8 nor Shift_JIS")
		}
		b = d
	}
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	if tab {
		r.Comma = '\t'
	}
	g := sheetGrid{Name: name, Rows: [][]string{}}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return sheetGrid{}, err
		}
		if len(g.Rows) == maxSheetRows {
			g.Cut = true
			break
		}
		if len(rec) > maxSheetCols {
			rec, g.Cut = rec[:maxSheetCols], true
		}
		g.Rows = append(g.Rows, rec)
	}
	return g, nil
}

// zipDecoder opens the parts of an Office file (a zip of XML parts).
type zipDecoder struct{ files map[string]*zip.File }

func openOfficeZip(r io.ReaderAt, size int64) (*zipDecoder, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("not an Office file: %w", err)
	}
	d := &zipDecoder{files: map[string]*zip.File{}}
	for _, f := range z.File {
		// Some Windows tools write the part names with backslashes.
		d.files[strings.ReplaceAll(f.Name, "\\", "/")] = f
	}
	return d, nil
}

func (d *zipDecoder) open(name string) (io.ReadCloser, error) {
	f := d.files[name]
	if f == nil {
		return nil, fmt.Errorf("%s is missing", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(rc, 256<<20), rc}, nil
}

func (d *zipDecoder) decode(name string, v any) error {
	rc, err := d.open(name)
	if err != nil {
		return err
	}
	defer rc.Close()
	return xml.NewDecoder(rc).Decode(v)
}

// XLSXSheets gives every sheet of a workbook as a grid of cell text: shared
// and inline strings resolved, dates shown as dates, merged areas kept.
// Formulas show their last computed value.
func XLSXSheets(r io.ReaderAt, size int64) ([]sheetGrid, error) {
	z, err := openOfficeZip(r, size)
	if err != nil {
		return nil, err
	}
	var wb struct {
		Pr struct {
			Date1904 string `xml:"date1904,attr"`
		} `xml:"workbookPr"`
		Sheets   []struct {
			Name  string `xml:"name,attr"`
			State string `xml:"state,attr"`
			RID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := z.decode("xl/workbook.xml", &wb); err != nil {
		return nil, err
	}
	var rels struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := z.decode("xl/_rels/workbook.xml.rels", &rels); err != nil {
		return nil, err
	}
	target := map[string]string{}
	for _, rel := range rels.Rel {
		t := strings.TrimPrefix(rel.Target, "/")
		if !strings.HasPrefix(t, "xl/") {
			t = path.Join("xl", t)
		}
		target[rel.ID] = t
	}
	type run struct {
		T string `xml:"t"`
	}
	type rich struct {
		T string `xml:"t"`
		R []run  `xml:"r"`
	}
	text := func(s rich) string {
		var b strings.Builder
		b.WriteString(s.T)
		for _, r := range s.R {
			b.WriteString(r.T)
		}
		return b.String()
	}
	var sst struct {
		SI []rich `xml:"si"`
	}
	if z.files["xl/sharedStrings.xml"] != nil {
		if err := z.decode("xl/sharedStrings.xml", &sst); err != nil {
			return nil, err
		}
	}
	dateStyle := xlsxDateStyles(z)
	date1904 := wb.Pr.Date1904 == "1" || wb.Pr.Date1904 == "true"

	var out []sheetGrid
	cells := 0
	for _, s := range wb.Sheets {
		var sh struct {
			Rows []struct {
				R int `xml:"r,attr"`
				C []struct {
					Ref string `xml:"r,attr"`
					T   string `xml:"t,attr"`
					S   int    `xml:"s,attr"`
					V   string `xml:"v"`
					IS  rich   `xml:"is"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
			Merges []struct {
				Ref string `xml:"ref,attr"`
			} `xml:"mergeCells>mergeCell"`
		}
		if err := z.decode(target[s.RID], &sh); err != nil {
			// A chart sheet or a dialog sheet has no cells.
			out = append(out, sheetGrid{Name: s.Name, Hidden: s.State != "" && s.State != "visible", Rows: [][]string{}})
			continue
		}
		g := sheetGrid{Name: s.Name, Hidden: s.State != "" && s.State != "visible"}
		grid := map[[2]int]string{}
		maxRow, maxCol := -1, -1
		nextRow := 0
		for _, row := range sh.Rows {
			ri := nextRow
			if row.R > 0 {
				ri = row.R - 1
			}
			nextRow = ri + 1
			if ri >= maxSheetRows {
				g.Cut = true
				continue
			}
			nextCol := 0
			for _, c := range row.C {
				ci := nextCol
				if c.Ref != "" {
					if rr, cc, ok := cellRef(c.Ref); ok {
						ri, ci = rr, cc
					}
				}
				nextCol = ci + 1
				if ci >= maxSheetCols {
					g.Cut = true
					continue
				}
				v := c.V
				switch c.T {
				case "s":
					if i, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && i >= 0 && i < len(sst.SI) {
						v = text(sst.SI[i])
					}
				case "inlineStr":
					v = text(c.IS)
				case "b":
					v = map[string]string{"0": "FALSE", "1": "TRUE"}[c.V]
				case "", "n":
					if kind := dateStyle[c.S]; kind != "" && v != "" {
						v = excelDate(v, kind, date1904)
					}
				}
				if v == "" {
					continue
				}
				if cells == maxSheetCells {
					g.Cut = true
					break
				}
				cells++
				grid[[2]int{ri, ci}] = v
				maxRow, maxCol = max(maxRow, ri), max(maxCol, ci)
			}
		}
		for _, m := range sh.Merges {
			a, b, ok := strings.Cut(m.Ref, ":")
			if !ok {
				continue
			}
			r1, c1, ok1 := cellRef(a)
			r2, c2, ok2 := cellRef(b)
			if !ok1 || !ok2 || r1 > maxRow || c1 > maxCol {
				continue
			}
			r2, c2 = min(r2, maxRow), min(c2, maxCol)
			if r2 > r1 || c2 > c1 {
				g.Merges = append(g.Merges, mergeArea{Row: r1, Col: c1, RowSpan: r2 - r1 + 1, ColSpan: c2 - c1 + 1})
			}
		}
		g.Rows = make([][]string, maxRow+1)
		for i := range g.Rows {
			g.Rows[i] = make([]string, maxCol+1)
		}
		for k, v := range grid {
			g.Rows[k[0]][k[1]] = v
		}
		out = append(out, g)
	}
	if len(out) == 0 {
		return nil, errors.New("no sheet found")
	}
	return out, nil
}

// cellRef reads "AB12" as row 11, column 27, zero-based.
func cellRef(ref string) (row, col int, ok bool) {
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' {
		col = col*26 + int(ref[i]-'A'+1)
		i++
	}
	if i == 0 || i == len(ref) || i > 3 {
		return 0, 0, false
	}
	n, err := strconv.Atoi(strings.ReplaceAll(ref[i:], "$", ""))
	if err != nil || n < 1 {
		return 0, 0, false
	}
	return n - 1, col - 1, true
}

var fmtLiteral = regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.`)

// xlsxDateStyles maps a cell style index to "date", "time" or "datetime" for
// the styles whose number format shows a date or a time.
func xlsxDateStyles(z *zipDecoder) map[int]string {
	out := map[int]string{}
	var st struct {
		NumFmts []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		XF []struct {
			NumFmt int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	if z.files["xl/styles.xml"] == nil || z.decode("xl/styles.xml", &st) != nil {
		return out
	}
	custom := map[int]string{}
	for _, f := range st.NumFmts {
		custom[f.ID] = f.Code
	}
	for i, xf := range st.XF {
		if code, ok := custom[xf.NumFmt]; ok {
			c := strings.ToLower(fmtLiteral.ReplaceAllString(code, ""))
			c, _, _ = strings.Cut(c, ";")
			c = strings.ReplaceAll(strings.ReplaceAll(c, "am/pm", ""), "a/p", "")
			d, t := strings.ContainsAny(c, "yd"), strings.ContainsAny(c, "hs")
			if !d && !t && strings.Contains(c, "m") {
				d = true // m alone is a month; next to h or s it is minutes
			}
			switch {
			case d && t:
				out[i] = "datetime"
			case d:
				out[i] = "date"
			case t:
				out[i] = "time"
			}
			continue
		}
		switch id := xf.NumFmt; {
		case id >= 14 && id <= 17, id >= 27 && id <= 31, id >= 34 && id <= 36, id >= 50 && id <= 58:
			out[i] = "date"
		case id >= 18 && id <= 21, id >= 45 && id <= 47, id == 32, id == 33:
			out[i] = "time"
		case id == 22:
			out[i] = "datetime"
		}
	}
	return out
}

// excelDate shows a date serial as a date, a time or both.
func excelDate(v, kind string, date1904 bool) string {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 || f > 2958465 {
		return v
	}
	base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		base = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	days := math.Floor(f)
	secs := math.Round((f - days) * 86400)
	t := base.AddDate(0, 0, int(days)).Add(time.Duration(secs) * time.Second)
	switch kind {
	case "time":
		return t.Format("15:04:05")
	case "datetime":
		return t.Format("2006-01-02 15:04")
	}
	return t.Format("2006-01-02")
}

var headingStyle = regexp.MustCompile(`(?i)^(?:heading\s*|見出し\s*)?([1-6])$`)

// DOCXMarkdown gives the text of a Word document as Markdown: headings,
// paragraphs, list items and tables. Pictures and formatting are left out.
func DOCXMarkdown(r io.ReaderAt, size int64) (string, error) {
	z, err := openOfficeZip(r, size)
	if err != nil {
		return "", err
	}
	rc, err := z.open("word/document.xml")
	if err != nil {
		return "", err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var (
		out       strings.Builder
		para      strings.Builder
		style     string
		listItem  bool
		inPara    bool
		tblDepth  int
		rows      [][]string
		row       []string
		cell      strings.Builder
		cellParas int
	)
	flushTable := func() {
		if len(rows) == 0 {
			return
		}
		width := 0
		for _, r := range rows {
			width = max(width, len(r))
		}
		for i, r := range rows {
			for len(r) < width {
				r = append(r, "")
			}
			out.WriteString("| " + strings.Join(r, " | ") + " |\n")
			if i == 0 {
				out.WriteString("|" + strings.Repeat(" --- |", width) + "\n")
			}
		}
		out.WriteString("\n")
		rows = nil
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				tblDepth++
			case "tr":
				if tblDepth == 1 {
					row = nil
				}
			case "tc":
				if tblDepth == 1 {
					cell.Reset()
					cellParas = 0
				}
			case "p":
				inPara, style, listItem = true, "", false
				para.Reset()
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" {
						style = a.Value
					}
				}
			case "numPr":
				listItem = true
			case "tab":
				if inPara {
					para.WriteString(" ")
				}
			case "br", "cr":
				if inPara {
					para.WriteString(" ")
				}
			case "t":
				var s string
				if err := dec.DecodeElement(&s, &t); err != nil {
					return "", err
				}
				para.WriteString(s)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p":
				inPara = false
				txt := strings.TrimSpace(para.String())
				if tblDepth > 0 {
					if txt != "" {
						if cellParas > 0 {
							cell.WriteString(" ")
						}
						cell.WriteString(txt)
						cellParas++
					}
					continue
				}
				if txt == "" {
					continue
				}
				switch m := headingStyle.FindStringSubmatch(style); {
				case strings.EqualFold(style, "Title"):
					out.WriteString("# " + txt + "\n\n")
				case m != nil:
					out.WriteString(strings.Repeat("#", int(m[1][0]-'0')) + " " + txt + "\n\n")
				case listItem:
					out.WriteString("- " + txt + "\n")
				default:
					out.WriteString(txt + "\n\n")
				}
			case "tc":
				if tblDepth == 1 {
					row = append(row, strings.ReplaceAll(cell.String(), "|", "\\|"))
				}
			case "tr":
				if tblDepth == 1 {
					rows = append(rows, row)
				}
			case "tbl":
				tblDepth--
				if tblDepth == 0 {
					out.WriteString("\n")
					flushTable()
				}
			}
		}
	}
	return strings.TrimSpace(out.String()) + "\n", nil
}

var slidePart = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

// PPTXMarkdown gives the text of each slide of a presentation, in slide
// order, one heading per slide and one line per paragraph.
func PPTXMarkdown(r io.ReaderAt, size int64) (string, error) {
	z, err := openOfficeZip(r, size)
	if err != nil {
		return "", err
	}
	var nums []int
	for name := range z.files {
		if m := slidePart.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			nums = append(nums, n)
		}
	}
	if len(nums) == 0 {
		return "", errors.New("no slide found")
	}
	sort.Ints(nums)
	var out strings.Builder
	for _, n := range nums {
		fmt.Fprintf(&out, "## Slide %d\n\n", n)
		rc, err := z.open(fmt.Sprintf("ppt/slides/slide%d.xml", n))
		if err != nil {
			return "", err
		}
		dec := xml.NewDecoder(rc)
		var para strings.Builder
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				rc.Close()
				return "", err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "p":
					para.Reset()
				case "t":
					var s string
					if err := dec.DecodeElement(&s, &t); err != nil {
						rc.Close()
						return "", err
					}
					para.WriteString(s)
				case "br":
					para.WriteString(" ")
				}
			case xml.EndElement:
				if t.Name.Local == "p" {
					if txt := strings.TrimSpace(para.String()); txt != "" {
						out.WriteString("- " + txt + "\n")
					}
				}
			}
		}
		rc.Close()
		out.WriteString("\n")
	}
	return strings.TrimSpace(out.String()) + "\n", nil
}
