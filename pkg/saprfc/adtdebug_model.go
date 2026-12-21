package saprfc

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
)

// The typed half of the ADT debugger surface. The methods next door return the
// raw HTTP envelope, which is what a REPL and a tunnel test want; everything
// that has to *reason* about a stop — an MCP tool, a boundary capture — wants
// the model instead. The documents are SAP's own, so the parsers are the ones
// in pkg/adt and not a second copy.

// StackInfo returns the attached debuggee's call stack, parsed.
func (d *Debugger) StackInfo(ctx context.Context) (*adt.DebugStackInfo, error) {
	res, err := d.ADTStack(ctx)
	if err != nil {
		return nil, err
	}
	return adt.ParseStackXML(res.Body)
}

// Vars reads named variables and parses them. Empty names read the two roots.
func (d *Debugger) Vars(ctx context.Context, names []string) ([]adt.DebugVariable, error) {
	res, err := d.ADTVariables(ctx, names)
	if err != nil {
		return nil, err
	}
	return adt.ParseVariablesXML(res.Body)
}

// Expand returns the children of one composite variable — a structure's
// components, a table's rows, or one of the debugger's synthetic roots.
// maxExpandedTableRows bounds what one expansion asks for. A debugger stops in
// code that may hold a table of a million rows, and reading all of them would
// hang the session it is trying to describe.
const maxExpandedTableRows = 99

// TableSample says what an expansion actually read. A table small enough is
// read whole; a larger one is sampled, and then the difference matters — a
// caller shown rows 1..99 of a million-row table has been told almost nothing
// and, worse, has no way to tell that from a table with 99 rows in it.
type TableSample struct {
	// Lines is how many rows the table holds.
	Lines int
	// Rows are the row numbers actually read, in order.
	Rows []int
}

// Partial reports whether rows were left unread.
func (s *TableSample) Partial() bool {
	return s != nil && len(s.Rows) < s.Lines
}

// tableRowSample chooses which rows to read from a table of `lines` rows within
// a budget of requests.
//
// Reading the first N is the obvious thing and the least useful one: the head
// of a large table is where the least surprising data lives, and a bug in the
// last rows — a total that never accumulated, a key that never advanced — is
// invisible from there. So a table too large to read whole is sampled in three
// windows: the head, the middle, and the end. The end is worth as much as the
// head, and the middle says whether the two belong to the same run of data.
func tableRowSample(lines, budget int) []int {
	if lines <= 0 || budget <= 0 {
		return nil
	}
	if lines <= budget {
		rows := make([]int, 0, lines)
		for i := 1; i <= lines; i++ {
			rows = append(rows, i)
		}
		return rows
	}

	window := budget / 3
	if window < 1 {
		window = 1
	}
	middleStart := (lines-window)/2 + 1
	tailStart := lines - window + 1

	seen := make(map[int]bool, budget)
	rows := make([]int, 0, budget)
	take := func(from int) {
		for i := from; i < from+window && i <= lines; i++ {
			if i < 1 || seen[i] || len(rows) >= budget {
				continue
			}
			seen[i] = true
			rows = append(rows, i)
		}
	}
	take(1)
	take(middleStart)
	take(tailStart)

	sort.Ints(rows)
	return rows
}

// LastTableSample describes the rows the most recent expansion read, or nil if
// the last expansion was not of a table.
func (d *Debugger) LastTableSample() *TableSample {
	return d.lastTableSample
}

func (d *Debugger) Expand(ctx context.Context, parentID string) (*adt.DebugChildVariablesInfo, error) {
	d.lastTableSample = nil
	res, err := d.ADTChildVariables(ctx, []string{parentID})
	if err != nil {
		return nil, err
	}
	info, err := adt.ParseChildVariablesXML(res.Body)
	if err != nil {
		return nil, err
	}
	// A synthetic root such as @ROOT answers with hierarchies and no variables,
	// and that is a complete answer — Locals() is built on exactly that. Only an
	// answer empty of both is worth a second look.
	if info != nil && (len(info.Variables) > 0 || len(info.Hierarchies) > 0) {
		return info, nil
	}

	// An internal table is the one thing that does not expand by its own name:
	// SAP answers with an empty body rather than an error, so "expand this
	// table" looked like "this table has nothing in it" — even for a table that
	// had just been reported as holding two rows. Its rows are addressable, but
	// only one subscript at a time: LT_ROWS[1], LT_ROWS[2]. Ask for them.
	return d.expandTableRows(ctx, parentID, info)
}

// expandTableRows reads a table's rows as children, or reports that the
// variable was not a table after all — in which case the empty answer stands.
func (d *Debugger) expandTableRows(ctx context.Context, parentID string, empty *adt.DebugChildVariablesInfo) (*adt.DebugChildVariablesInfo, error) {
	described, err := d.Vars(ctx, []string{parentID})
	if err != nil || len(described) == 0 {
		// Nothing more to learn; the empty expansion was the answer, and it is
		// returned as it came rather than replaced by one we made up.
		return empty, nil
	}
	table := described[0]
	if table.MetaType != adt.DebugMetaTypeTable || table.TableLines <= 0 {
		return empty, nil
	}

	sample := tableRowSample(table.TableLines, maxExpandedTableRows)
	subscripts := make([]string, 0, len(sample))
	for _, row := range sample {
		subscripts = append(subscripts, fmt.Sprintf("%s[%d]", parentID, row))
	}
	// Kept so the caller can say which rows these are. A sample that presents
	// itself as the whole table is worse than no sample.
	d.lastTableSample = &TableSample{Lines: table.TableLines, Rows: sample}

	res, err := d.ADTChildVariables(ctx, subscripts)
	if err != nil {
		return nil, err
	}
	return adt.ParseChildVariablesXML(res.Body)
}

// localsRoot is the synthetic child of @ROOT that holds the current program's
// own data. The debugger also offers @GLOBALS, @ME and @DATAAGING there; the
// locals are what a caller asking "what are the variables" means.
const localsRoot = "@LOCALS"

// Locals reads the variables of the stack frame the debugger is sitting in.
//
// It takes two calls because the debugger's variable tree is addressed by id
// and the ids are only handed out by the level above: @ROOT names @LOCALS,
// @LOCALS names the program's own variables. Asking for "@LOCALS" directly
// works only because the id happens to be stable — the walk does not assume it,
// and falls back to every child of @ROOT when a release spells it differently.
func (d *Debugger) Locals(ctx context.Context) ([]adt.DebugVariable, error) {
	fv, err := d.FrameVars(ctx)
	if err != nil || fv == nil {
		return nil, err
	}
	return fv.All(), nil
}

// FrameVariables is what Locals read, and from where: a caller that prints
// the list has to be able to say whether these are the frame's own variables
// or, in a frame without any, the program's globals.
type FrameVariables struct {
	// Locals says @ROOT offered @LOCALS and Groups holds its children. When
	// false, the frame offered no locals root, and Groups hold every root it
	// did offer instead: @PARAMETERS in a subroutine, @GLOBALS always.
	Locals bool
	Groups []VariableGroup
}

// VariableGroup is the variables of one root, in SAP's order.
type VariableGroup struct {
	// Root is the root's id (@LOCALS, @PARAMETERS, @GLOBALS…), or "" when the
	// answer did not say which root its variables hang from.
	Root string
	Vars []adt.DebugVariable
}

// All is every variable of every group, in order.
func (f *FrameVariables) All() []adt.DebugVariable {
	if f == nil {
		return nil
	}
	var all []adt.DebugVariable
	for _, g := range f.Groups {
		all = append(all, g.Vars...)
	}
	return all
}

// FrameVars reads the variables of the stack frame the debugger is sitting in,
// as Locals does, and keeps which root each came from.
func (d *Debugger) FrameVars(ctx context.Context) (*FrameVariables, error) {
	roots, err := d.Expand(ctx, "@ROOT")
	if err != nil {
		return nil, err
	}
	if roots == nil {
		return nil, nil
	}

	var parents []string
	hasLocals := false
	for _, h := range roots.Hierarchies {
		if strings.EqualFold(h.ChildID, localsRoot) || strings.EqualFold(h.ChildName, localsRoot) {
			parents = []string{h.ChildID}
			hasLocals = true
			break
		}
	}
	if parents == nil {
		// No @LOCALS on this release: expand whatever @ROOT does offer, rather
		// than reporting "no variables" when there plainly are some.
		for _, h := range roots.Hierarchies {
			parents = append(parents, h.ChildID)
		}
	}
	if len(parents) == 0 {
		return &FrameVariables{Groups: []VariableGroup{{Vars: roots.Variables}}}, nil
	}
	// Remember them. The batched capture cannot afford to ask @ROOT and then
	// its children as two round trips per statement, and it used to guess
	// @LOCALS — which this release does not have, so every recorded trace came
	// out with no values in it at all.
	d.localsRoots = parents

	res, err := d.ADTChildVariables(ctx, parents)
	if err != nil {
		return nil, err
	}
	info, err := adt.ParseChildVariablesXML(res.Body)
	if err != nil {
		return nil, err
	}
	if info == nil {
		return &FrameVariables{Locals: hasLocals}, nil
	}
	return &FrameVariables{Locals: hasLocals, Groups: groupByRoot(parents, info)}, nil
}

// groupByRoot sorts the children of several roots read in one request back
// under their roots, by the hierarchy lines of the answer. One root needs no
// sorting; a variable no hierarchy line places stays in a group of its own
// with no root, rather than being put under one it may not belong to.
func groupByRoot(parents []string, info *adt.DebugChildVariablesInfo) []VariableGroup {
	if len(parents) == 1 {
		return []VariableGroup{{Root: parents[0], Vars: info.Variables}}
	}
	parentOf := make(map[string]string, len(info.Hierarchies))
	for _, h := range info.Hierarchies {
		parentOf[strings.ToUpper(h.ChildID)] = h.ParentID
	}
	byRoot := make(map[string]int, len(parents))
	groups := make([]VariableGroup, 0, len(parents)+1)
	for _, p := range parents {
		byRoot[strings.ToUpper(p)] = len(groups)
		groups = append(groups, VariableGroup{Root: p})
	}
	unplaced := -1
	for _, v := range info.Variables {
		if i, ok := byRoot[strings.ToUpper(parentOf[strings.ToUpper(v.ID)])]; ok {
			groups[i].Vars = append(groups[i].Vars, v)
			continue
		}
		if unplaced < 0 {
			unplaced = len(groups)
			groups = append(groups, VariableGroup{})
		}
		groups[unplaced].Vars = append(groups[unplaced].Vars, v)
	}
	// A root with nothing under it says nothing.
	kept := groups[:0]
	for _, g := range groups {
		if len(g.Vars) > 0 {
			kept = append(kept, g)
		}
	}
	return kept
}

// CursorProgram is the main program of the frame the debugger's cursor is on,
// or of the top frame when no frame carries the cursor; "" without a stack.
func CursorProgram(info *adt.DebugStackInfo) string {
	if info == nil || len(info.Stack) == 0 {
		return ""
	}
	i := cursorFrame(info)
	if i < 0 {
		i = 0
	}
	return strings.TrimSpace(info.Stack[i].ProgramName)
}

// rootLabel is how a variable list heads the variables of one root.
func rootLabel(root, program string) string {
	of := ""
	if program != "" {
		of = " of " + program
	}
	switch strings.ToUpper(root) {
	case "@LOCALS":
		return "Locals of the stopped frame"
	case "@PARAMETERS":
		return "Parameters of the stopped frame"
	case "@GLOBALS":
		return "Globals" + of
	case "":
		return "Variables (SAP did not say of which root)"
	}
	return "Variables under " + root
}

// FormatFrameVariables renders what FrameVars read under headings that say
// what it is. The frame's own locals head as they always did. A frame without
// a locals root says so first: in a FORM with no DATA of its own, forty
// globals of the function group under "Locals of the stopped frame" read as
// if the routine had declared them. program names whose globals they are, ""
// when it is not known.
//
// The initial variables of each group are counted, not printed (FormatLocals).
func FormatFrameVariables(fv *FrameVariables, program string) string {
	if fv == nil || len(fv.All()) == 0 {
		if fv != nil && !fv.Locals {
			return "No locals in this frame, and no parameters or globals either.\n"
		}
		return "Locals of the stopped frame:\n\nno variables at this stop"
	}
	var sb strings.Builder
	if !fv.Locals {
		sb.WriteString("No locals in this frame (SAP offers no @LOCALS root here). Instead:\n\n")
	}
	wrote := false
	for _, g := range fv.Groups {
		if len(g.Vars) == 0 {
			continue
		}
		if wrote {
			sb.WriteString("\n")
		}
		wrote = true
		root := g.Root
		if fv.Locals && root == "" {
			root = localsRoot
		}
		sb.WriteString(rootLabel(root, program) + ":\n\n")
		sb.WriteString(FormatLocals(g.Vars))
	}
	return sb.String()
}

// Column widths of a variable list. Each list sizes its columns to the widest
// entry it holds, up to these caps: a frame of short names gets short columns.
// A column wider than its cap pushes the next one right rather than running
// into it: two blanks always separate them.
const (
	varNameWidth = 30
	varTypeWidth = 24
	varColumnGap = "  "
)

// varWidths are the name and type column widths of one list.
type varWidths struct{ name, typ int }

// widthsFor sizes the columns to the variables shown, capped.
func widthsFor(vars []adt.DebugVariable) varWidths {
	w := varWidths{}
	for _, v := range vars {
		if n := utf8.RuneCountInString(varName(v)); n > w.name {
			w.name = n
		}
		if n := utf8.RuneCountInString(displayTypeName(v.DeclaredTypeName)); n > w.typ {
			w.typ = n
		}
	}
	w.name = min(w.name, varNameWidth)
	w.typ = min(w.typ, varTypeWidth)
	return w
}

func varName(v adt.DebugVariable) string {
	if v.Name == "" {
		return v.ID
	}
	return v.Name
}

// varColumn pads s to width and adds the gap that separates it from the next
// column.
func varColumn(s string, width int) string {
	if n := utf8.RuneCountInString(s); n < width {
		s += strings.Repeat(" ", width-n)
	}
	return s + varColumnGap
}

// localTypeLabel stands in for the name SAP generates for a type that has none
// of its own — a DATA … TYPE inline or a LIKE of a local. \TYPE=%_T00004S… is
// thirty characters that say only "declared in the program".
const localTypeLabel = "(local type)"

// displayTypeName is a variable's declared type as a reader wants it.
func displayTypeName(name string) string {
	if strings.Contains(strings.ToUpper(name), `\TYPE=%`) {
		return localTypeLabel
	}
	return name
}

// formatVariableLine renders one variable: name, type, value, each column
// separated from the next by at least two blanks.
func formatVariableLine(v adt.DebugVariable, w varWidths) string {
	return formatVariableLineIn("", v, w)
}

// formatVariableLineIn is formatVariableLine indented by prefix; the lines of
// a value of several lines are indented with it.
func formatVariableLineIn(prefix string, v adt.DebugVariable, w varWidths) string {
	name := varName(v)
	var sb strings.Builder
	sb.WriteString(prefix)
	sb.WriteString(varColumn(name, w.name))
	sb.WriteString(varColumn(displayTypeName(v.DeclaredTypeName), w.typ))
	// The id to expand by is worth showing only when it is not the name the
	// line already starts with.
	ref := ""
	if v.ID != "" && !strings.EqualFold(v.ID, name) {
		ref = " → " + v.ID
	}
	switch {
	case v.MetaType == adt.DebugMetaTypeTable:
		fmt.Fprintf(&sb, "[%d lines]%s", v.TableLines, ref)
	case v.IsComplexType():
		fmt.Fprintf(&sb, "{…}%s", ref)
	default:
		// ABAP pads a fixed-length field to its full width, and justifies
		// some of them right, so the padding lands on either side. 200
		// blanks are not information; the exact bytes stay one 'eraw' away.
		// A value of several lines keeps them under its own column, so the
		// next lines do not read as variables of their own.
		value := strings.TrimSpace(strings.ReplaceAll(v.Value, "\r\n", "\n"))
		if strings.Contains(value, "\n") {
			indent := "\n" + strings.Repeat(" ", utf8.RuneCountInString(sb.String()))
			lines := strings.Split(value, "\n")
			for i := range lines {
				lines[i] = strings.TrimRight(lines[i], " \t")
			}
			value = strings.Join(lines, indent)
		}
		sb.WriteString(value)
	}
	// The flag is about the value string SAP rendered, and a composite's value
	// is not shown — "{…}" stands for it. SAP sets it on some structures and
	// not others (by all appearances those whose flat rendering it cut at its
	// length limit), so one read "{…} …(truncated)" and the next "{…}", though
	// neither line had lost anything it shows.
	if v.IsValueIncomplete && !v.IsComplexType() {
		sb.WriteString(" …(truncated)")
	}
	return strings.TrimRight(sb.String(), " ")
}

// FormatVariables renders a variable list the way a terminal wants it: one line
// per variable, the composite ones marked with the id needed to expand them.
func FormatVariables(vars []adt.DebugVariable) string {
	if len(vars) == 0 {
		return "no variables at this stop"
	}
	w := widthsFor(vars)
	var sb strings.Builder
	for _, v := range vars {
		sb.WriteString(formatVariableLine(v, w))
		sb.WriteString("\n")
	}
	return sb.String()
}

// FormatLocals renders the variables of a frame for a reader who did not name
// any: the ones still holding their initial value are counted, not printed.
// A frame of forty locals of which three have been assigned is three lines of
// news and thirty-seven of noise; whoever wants one of the others names it.
func FormatLocals(vars []adt.DebugVariable) string {
	if len(vars) == 0 {
		return "no variables at this stop"
	}
	var shown []adt.DebugVariable
	initial := 0
	for _, v := range vars {
		if IsInitialVariable(v) {
			initial++
			continue
		}
		shown = append(shown, v)
	}
	var sb strings.Builder
	if len(shown) > 0 {
		sb.WriteString(FormatVariables(shown))
	}
	if initial > 0 {
		fmt.Fprintf(&sb, "%d more are initial and were left out; name them to read them.\n", initial)
	}
	return sb.String()
}

// notFoundSuffix marks a name the caller asked for and SAP did not return.
const notFoundSuffix = "  (not found: no such variable or line)"

// FormatNamedVariables renders the variables a caller named, in the order named,
// every one of them: a name SAP did not answer for — a line of an empty table,
// a misspelt variable — gets a line saying so instead of vanishing, which read
// as if it had never been asked for.
func FormatNamedVariables(names []string, vars []adt.DebugVariable) string {
	return FormatNamedVariablesExpanded(names, vars, nil)
}

// maxComponentsShown bounds the components listed under one structure. A
// structure of 200 fields is a screen of them; whoever wants the rest names
// them.
const maxComponentsShown = 40

// Expansion is what reading one structure's components gave.
type Expansion struct {
	Vars []adt.DebugVariable
	Err  error
}

// ExpandStructures reads the components of every structure among vars — a
// structure named, or one line of a table of structures — one request each,
// keyed by the variable's id in upper case. Only structures: a table's rows
// are not components, and a reference is not followed.
func (d *Debugger) ExpandStructures(ctx context.Context, vars []adt.DebugVariable) map[string]Expansion {
	out := map[string]Expansion{}
	for _, v := range vars {
		if v.MetaType != adt.DebugMetaTypeStructure || v.ID == "" {
			continue
		}
		key := strings.ToUpper(v.ID)
		if _, done := out[key]; done {
			continue
		}
		info, err := d.Expand(ctx, v.ID)
		e := Expansion{Err: err}
		if info != nil {
			e.Vars = info.Variables
		}
		out[key] = e
	}
	return out
}

// componentName is a component's name under its structure: SAP may answer
// with the whole path, CUSTOMER-NAME, where NAME is what the indented line
// needs.
func componentName(parent, c adt.DebugVariable) string {
	name := varName(c)
	for _, p := range []string{parent.ID, parent.Name} {
		if p != "" && len(name) > len(p)+1 && strings.EqualFold(name[:len(p)+1], p+"-") {
			return name[len(p)+1:]
		}
	}
	return name
}

// writeComponents lists a structure's components under its line, one level
// deep and indented. A component that is itself composite shows the id to
// name it by.
func writeComponents(sb *strings.Builder, parent adt.DebugVariable, e Expansion) {
	const indent = "  "
	switch {
	case e.Err != nil:
		fmt.Fprintf(sb, "%s(components could not be read: %v)\n", indent, e.Err)
		return
	case len(e.Vars) == 0:
		sb.WriteString(indent + "(SAP returned no components)\n")
		return
	}
	shown := e.Vars
	if len(shown) > maxComponentsShown {
		shown = shown[:maxComponentsShown]
	}
	comps := make([]adt.DebugVariable, len(shown))
	for i, c := range shown {
		c.Name = componentName(parent, c)
		comps[i] = c
	}
	w := widthsFor(comps)
	for _, c := range comps {
		sb.WriteString(formatVariableLineIn(indent, c, w))
		sb.WriteString("\n")
	}
	if more := len(e.Vars) - len(shown); more > 0 {
		fmt.Fprintf(sb, "%s… %d more components; name one (%s-…) to read it.\n", indent, more, varName(parent))
	}
}

// FormatNamedVariablesExpanded is FormatNamedVariables with the components of
// the structures among them listed under each, as ExpandStructures read them.
func FormatNamedVariablesExpanded(names []string, vars []adt.DebugVariable, components map[string]Expansion) string {
	if len(names) == 0 {
		return FormatVariables(vars)
	}
	writeLine := func(sb *strings.Builder, v adt.DebugVariable, w varWidths) {
		sb.WriteString(formatVariableLine(v, w))
		sb.WriteString("\n")
		if e, ok := components[strings.ToUpper(v.ID)]; ok && v.ID != "" {
			writeComponents(sb, v, e)
		}
	}
	used := make([]bool, len(vars))
	find := func(name string) int {
		for i, v := range vars {
			if used[i] {
				continue
			}
			if strings.EqualFold(v.ID, name) || strings.EqualFold(v.Name, name) {
				return i
			}
		}
		return -1
	}
	// SAP answering as many as were asked means every one came back, whatever
	// spelling it chose for the id; only a short answer has names missing.
	short := len(vars) < len(names)
	w := widthsFor(vars)
	if short {
		for _, name := range names {
			w.name = max(w.name, min(utf8.RuneCountInString(name), varNameWidth))
		}
	}
	var sb strings.Builder
	for _, name := range names {
		if i := find(name); i >= 0 {
			used[i] = true
			writeLine(&sb, vars[i], w)
			continue
		}
		if short {
			sb.WriteString(name + notFoundSuffix + "\n")
		}
	}
	// Whatever SAP returned under a spelling none of the names matched.
	for i, v := range vars {
		if !used[i] {
			writeLine(&sb, v, w)
		}
	}
	return sb.String()
}

// IsInitialVariable reports whether a variable holds its type's initial value:
// an empty character field or string, a zero number, a blank date or time, a
// table without lines. A structure or a reference is never called initial —
// its value line does not say enough to tell.
func IsInitialVariable(v adt.DebugVariable) bool {
	if v.IsValueIncomplete {
		return false
	}
	switch v.MetaType {
	case adt.DebugMetaTypeTable:
		return v.TableLines == 0
	case adt.DebugMetaTypeSimple, adt.DebugMetaTypeString, "":
	default:
		return false
	}
	value := strings.TrimSpace(v.Value)
	if value == "" {
		return true
	}
	switch strings.ToUpper(strings.TrimSpace(v.TechnicalType)) {
	case "C", "STRING", "CSTRING", "G":
		// Character-like: initial is blank, and "0" is a value someone put there.
		return false
	case "X", "XSTRING", "Y":
		return strings.Trim(value, "0") == ""
	}
	return zeroLiteral(value)
}

// zeroLiteral reports whether a value as the debugger prints it is a zero of
// some numeric type: 0, 0.00, 0-, 00000000 (a date), 000000 (a time),
// 0.0000000000000000E+00 (a float).
func zeroLiteral(value string) bool {
	mantissa := value
	if i := strings.IndexAny(value, "Ee"); i > 0 {
		mantissa = value[:i]
		exp := strings.TrimLeft(value[i+1:], "+-")
		if exp == "" || strings.Trim(exp, "0123456789") != "" {
			return false
		}
	}
	zero := false
	for _, r := range mantissa {
		switch r {
		case '0':
			zero = true
		case '.', ',', '+', '-', ' ':
		default:
			return false
		}
	}
	return zero
}

// FramePlace renders where a frame is: INCLUDE:LINE (PROGRAM) when the line
// is in an include of the program, PROGRAM:LINE when it is in the program's own
// source.
//
// It used to be PROGRAM/INCLUDE:LINE, which a namespace makes unreadable: the
// separator is the same character the namespace is written with, and
// /1BCDWB/SAPLSF00000417//1BCDWB/LSF00000417F01:918 cannot be split without
// knowing the names already. A parenthesis cannot occur in either name.
func FramePlace(program, include string, line int) string {
	program, include = strings.TrimSpace(program), strings.TrimSpace(include)
	switch {
	case include == "" || strings.EqualFold(include, program):
		return fmt.Sprintf("%s:%d", program, line)
	case program == "":
		return fmt.Sprintf("%s:%d", include, line)
	}
	return fmt.Sprintf("%s:%d (%s)", include, line, program)
}

// stackLine renders one frame. n is its number in the printed stack.
func stackLine(e adt.DebugStackEntry, n int, cursor bool) string {
	marker := "  "
	if cursor {
		marker = "→ "
	}
	line := fmt.Sprintf("%s[%d] %s %s %s", marker, n,
		FramePlace(e.ProgramName, e.IncludeName, e.Line), strings.TrimSpace(e.EventType), strings.TrimSpace(e.EventName))
	return strings.TrimRight(line, " ") + "\n"
}

// cursorFrame is the index of the frame the debugger's cursor is on, or -1.
// SAP's positions are not unique across stack types, so the first match wins:
// one arrow, not two.
func cursorFrame(info *adt.DebugStackInfo) int {
	for i, e := range info.Stack {
		if e.StackPosition == info.DebugCursorStackIndex {
			return i
		}
	}
	return -1
}

// FormatStack renders a call stack, top first, marking the frame the debugger
// is in. Frames are numbered by position — the top is the highest number, the
// bottom 1 — and not by SAP's stackPosition, which repeats across stack types
// (an ABAP frame and the dynpro frame under it can both say 1).
func FormatStack(info *adt.DebugStackInfo) string {
	if info == nil || len(info.Stack) == 0 {
		return "no stack — nothing is attached"
	}
	cursor := cursorFrame(info)
	var sb strings.Builder
	for i, e := range info.Stack {
		sb.WriteString(stackLine(e, len(info.Stack)-i, i == cursor))
	}
	return sb.String()
}

// FormatStackStep renders the stack after a step, against the stack printed
// before it. The two are compared from the bottom up: the frames both share
// there — the caller chain the step did not touch — are one line saying how
// many, and only the frames above them are printed. A step within one routine
// prints its top frame; a call prints the new frame (and nothing else, the
// caller's line has not moved); a return prints the caller at its new line.
// With nothing shared, or no earlier stack, it prints in full.
//
// At least the top frame is always printed. Frames keep their numbers: the
// bottom is 1 whether or not it is shown.
//
// The shape is read by a UI: every frame line is exactly FormatStack's, and
// the last line is "  (N frames below unchanged; GET_STACK lists them)".
func FormatStackStep(prev, cur *adt.DebugStackInfo) string {
	if cur == nil || len(cur.Stack) == 0 {
		return FormatStack(cur)
	}
	n := len(cur.Stack)
	same := min(commonBottom(prev, cur), n-1)
	if same <= 0 {
		return FormatStack(cur)
	}
	cursor := cursorFrame(cur)
	var sb strings.Builder
	for i := 0; i < n-same; i++ {
		sb.WriteString(stackLine(cur.Stack[i], n-i, i == cursor))
	}
	fmt.Fprintf(&sb, "  (%d frames below unchanged; GET_STACK lists them)\n", same)
	return sb.String()
}

// commonBottom counts the frames two stacks share from the bottom up: the
// same program, include, line and event, in the same position from the end.
func commonBottom(prev, cur *adt.DebugStackInfo) int {
	if prev == nil || cur == nil {
		return 0
	}
	a, b := prev.Stack, cur.Stack
	k := 0
	for k < len(a) && k < len(b) && sameFrame(a[len(a)-1-k], b[len(b)-1-k]) {
		k++
	}
	return k
}

func sameFrame(a, b adt.DebugStackEntry) bool {
	return a.ProgramName == b.ProgramName && a.IncludeName == b.IncludeName && a.Line == b.Line &&
		a.EventType == b.EventType && a.EventName == b.EventName
}

// StackMove names how a step moved through the call chain, in one word:
// "entered" when the stack grew on top of the whole earlier one (a call),
// "returned" when it shrank to a part of the earlier one (the caller may have
// moved on a line), and "" for anything else — a step within the routine, a
// jump elsewhere, or no earlier stack to compare with.
func StackMove(prev, cur *adt.DebugStackInfo) string {
	if prev == nil || cur == nil || len(prev.Stack) == 0 || len(cur.Stack) == 0 {
		return ""
	}
	k := commonBottom(prev, cur)
	switch {
	case len(cur.Stack) > len(prev.Stack) && k == len(prev.Stack):
		return "entered"
	case len(cur.Stack) < len(prev.Stack) && k >= len(cur.Stack)-1:
		return "returned"
	}
	return ""
}

// StackBelowTopUnchanged reports whether two stacks have the same number of
// frames and agree on every frame but the top one: program, include, line and
// event.
func StackBelowTopUnchanged(prev, cur *adt.DebugStackInfo) bool {
	if prev == nil || cur == nil || len(cur.Stack) < 2 || len(prev.Stack) != len(cur.Stack) {
		return false
	}
	for i := 1; i < len(cur.Stack); i++ {
		a, b := prev.Stack[i], cur.Stack[i]
		if a.ProgramName != b.ProgramName || a.IncludeName != b.IncludeName || a.Line != b.Line ||
			a.EventType != b.EventType || a.EventName != b.EventName {
			return false
		}
	}
	return true
}

// SetVariable overwrites a variable in the stopped frame.
//
// The debugger is not only an observer: the value goes in and the next
// statement computes with it. Proven on A4H over both transports — LV_LOW came
// out of the database as 46, was overwritten with 900, and the following
// statement produced 901 rather than 47.
//
// That is what makes a scenario harness possible: reach a point by whatever
// route, then set the inputs to the case you actually want to exercise instead
// of arranging for the system to produce it. Save what was there first if the
// session is somebody else's — this changes real execution, including what it
// writes to the database.
func (d *Debugger) SetVariable(ctx context.Context, name, value string) error {
	q := url.Values{}
	q.Set("method", "setVariableValue")
	q.Set("variableName", name)

	res, err := d.ADT(ctx, "POST", "/sap/bc/adt/debugger?"+q.Encode(),
		[]ADTHeader{{Name: "Accept", Value: "text/plain"}}, []byte(value))
	if err != nil {
		return err
	}
	if res.Status < 200 || res.Status >= 300 {
		return adtError("setVariableValue", res)
	}
	return nil
}

// GoToFrame moves the debugger's cursor to another stack frame, so the
// variables read next are that frame's own.
//
// It is how the caller's half of a call boundary is reached: stopped inside a
// unit, step up one frame and the arguments as the caller sees them are
// readable. The uri is a frame's StackURI from the stack document.
// GoToFrameAt moves the cursor to a frame by its position in the stack, which
// is how a person refers to one — "the caller", "frame 2" — rather than by the
// URI SAP names it with. The URI is a long opaque string that only exists in
// the output of a previous stack read, so requiring it means no script can move
// frames, and neither can anything driving the debugger programmatically.
//
// Positions are 1-based and count from the innermost frame, the same order the
// stack is printed in.
func (d *Debugger) GoToFrameAt(ctx context.Context, position int) error {
	info, err := d.StackInfo(ctx)
	if err != nil {
		return err
	}
	if position < 1 || position > len(info.Stack) {
		return fmt.Errorf("the stack has %d frames; there is no frame %d", len(info.Stack), position)
	}
	uri := info.Stack[position-1].StackURI
	if strings.TrimSpace(uri) == "" {
		return fmt.Errorf("frame %d carries no URI to move to; this release may not allow moving to it", position)
	}
	return d.GoToFrame(ctx, uri)
}

func (d *Debugger) GoToFrame(ctx context.Context, stackURI string) error {
	res, err := d.ADT(ctx, "PUT", stackURI, nil, nil)
	if err != nil {
		return err
	}
	if res.Status < 200 || res.Status >= 300 {
		return adtError("goToStack", res)
	}
	return nil
}

// localsRootsFor returns the hierarchy roots that hold the stopped frame's
// variables on this system, discovering them once per session.
//
// SAP does not agree with itself about the name: some releases offer @LOCALS,
// this one offers @GLOBALS and, inside a subroutine, @PARAMETERS. Asking @ROOT
// is how you find out, and the answer holds for the session.
func (d *Debugger) localsRootsFor(ctx context.Context) []string {
	if len(d.localsRoots) > 0 {
		return d.localsRoots
	}
	roots, err := d.Expand(ctx, "@ROOT")
	if err != nil || roots == nil {
		return []string{localsRoot}
	}
	var parents []string
	for _, h := range roots.Hierarchies {
		if strings.EqualFold(h.ChildID, localsRoot) || strings.EqualFold(h.ChildName, localsRoot) {
			parents = []string{h.ChildID}
			break
		}
	}
	if parents == nil {
		for _, h := range roots.Hierarchies {
			parents = append(parents, h.ChildID)
		}
	}
	if len(parents) == 0 {
		return []string{localsRoot}
	}
	d.localsRoots = parents
	return parents
}

// FormatRowRanges renders row numbers as compact ranges — "1-33, 500-532,
// 999967-999999" rather than a wall of numbers.
func FormatRowRanges(rows []int) string {
	if len(rows) == 0 {
		return "none"
	}
	var parts []string
	start, prev := rows[0], rows[0]
	flush := func() {
		if start == prev {
			parts = append(parts, fmt.Sprintf("%d", start))
			return
		}
		parts = append(parts, fmt.Sprintf("%d-%d", start, prev))
	}
	for _, row := range rows[1:] {
		if row == prev+1 {
			prev = row
			continue
		}
		flush()
		start, prev = row, row
	}
	flush()
	return strings.Join(parts, ", ")
}
