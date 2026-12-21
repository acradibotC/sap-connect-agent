package saprfc

import (
	"fmt"
	"strings"
	"testing"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
)

// A generated type name used to run straight into the value: the name SAP
// gives an anonymous type is longer than the type column, and the column had
// no gap after it.
func TestFormatVariablesShowsLocalTypeAndKeepsGaps(t *testing.T) {
	vars := []adt.DebugVariable{
		{Name: "RES_P1[2]-OFFSET", DeclaredTypeName: `\TYPE=%_T00004S00000110O000000156812`, MetaType: adt.DebugMetaTypeSimple, Value: "12"},
		{Name: "CHAR_A1", DeclaredTypeName: `\TYPE=%_T00006S00000000O0000000297ab123`, MetaType: adt.DebugMetaTypeSimple, Value: "AB  "},
		{ID: "ITAB_G", Name: "ITAB_G", DeclaredTypeName: "ZDEMO_VERY_LONG_TABLE_TYPE_NAME", MetaType: adt.DebugMetaTypeTable, TableLines: 3},
		{Name: "A_NAME_LONGER_THAN_THE_THIRTY_COLUMNS", DeclaredTypeName: "I", MetaType: adt.DebugMetaTypeSimple, Value: "7"},
	}
	got := strings.Split(strings.TrimRight(FormatVariables(vars), "\n"), "\n")
	want := []string{
		fmt.Sprintf("%-30s  %-24s  %s", "RES_P1[2]-OFFSET", "(local type)", "12"),
		fmt.Sprintf("%-30s  %-24s  %s", "CHAR_A1", "(local type)", "AB"),
		fmt.Sprintf("%-30s  %s  %s", "ITAB_G", "ZDEMO_VERY_LONG_TABLE_TYPE_NAME", "[3 lines]"),
		fmt.Sprintf("%s  %-24s  %s", "A_NAME_LONGER_THAN_THE_THIRTY_COLUMNS", "I", "7"),
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d:\n got %q\nwant %q", i+1, got[i], want[i])
		}
	}
	if strings.Contains(strings.Join(got, "\n"), `\TYPE=`) {
		t.Error("a generated type name is still shown")
	}
}

// A real type name, even a program-local one with a name, stays as it is.
func TestDisplayTypeNameKeepsNamedTypes(t *testing.T) {
	for in, want := range map[string]string{
		"STRING":                          "STRING",
		`\PROGRAM=ZDEMO\TYPE=TY_ROW`:      `\PROGRAM=ZDEMO\TYPE=TY_ROW`,
		`\TYPE=%_T00004S00000110O0000001`: "(local type)",
		`\PROGRAM=ZDEMO\TYPE=%_T00004S00`: "(local type)",
		"":                                "",
	} {
		if got := displayTypeName(in); got != want {
			t.Errorf("displayTypeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsInitialVariable(t *testing.T) {
	cases := []struct {
		name string
		v    adt.DebugVariable
		want bool
	}{
		{"empty string", adt.DebugVariable{MetaType: adt.DebugMetaTypeString, TechnicalType: "STRING"}, true},
		{"blank char", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "C", Value: "    "}, true},
		{"char holding 0", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "C", Value: "0"}, false},
		{"integer 0", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "0"}, true},
		{"integer 10", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "10"}, false},
		{"packed 0.00", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "P", Value: "0.00"}, true},
		{"packed 0.50", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "P", Value: "0.50"}, false},
		{"blank date", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "D", Value: "00000000"}, true},
		{"a date", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "D", Value: "20261217"}, false},
		{"float zero", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "F", Value: "0.0000000000000000E+00"}, true},
		{"float one", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "F", Value: "1.0000000000000000E+00"}, false},
		{"zero, type unknown", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, Value: "0"}, true},
		{"hex zeros", adt.DebugVariable{MetaType: adt.DebugMetaTypeSimple, TechnicalType: "X", Value: "0000"}, true},
		{"empty table", adt.DebugVariable{MetaType: adt.DebugMetaTypeTable, TableLines: 0}, true},
		{"filled table", adt.DebugVariable{MetaType: adt.DebugMetaTypeTable, TableLines: 2}, false},
		{"structure", adt.DebugVariable{MetaType: adt.DebugMetaTypeStructure}, false},
		{"object reference", adt.DebugVariable{MetaType: adt.DebugMetaTypeObjectRef}, false},
		{"cut value", adt.DebugVariable{MetaType: adt.DebugMetaTypeString, IsValueIncomplete: true}, false},
	}
	for _, c := range cases {
		if got := IsInitialVariable(c.v); got != c.want {
			t.Errorf("%s: IsInitialVariable = %v, want %v", c.name, got, c.want)
		}
	}
}

// All locals: the initial ones are counted, not printed.
func TestFormatLocalsLeavesOutInitialOnes(t *testing.T) {
	vars := []adt.DebugVariable{
		{Name: "LV_TEXT", MetaType: adt.DebugMetaTypeString, TechnicalType: "STRING", Value: "hello"},
		{Name: "LV_EMPTY", MetaType: adt.DebugMetaTypeString, TechnicalType: "STRING"},
		{Name: "LV_COUNT", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "0"},
		{Name: "LV_AMOUNT", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "P", Value: "0.00"},
		{Name: "LV_DATE", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "D", Value: "00000000"},
		{ID: "LT_NONE", Name: "LT_NONE", MetaType: adt.DebugMetaTypeTable},
		{ID: "LT_ROWS", Name: "LT_ROWS", MetaType: adt.DebugMetaTypeTable, TableLines: 2},
	}
	got := FormatLocals(vars)
	for _, want := range []string{"LV_TEXT", "hello", "LT_ROWS", "[2 lines]",
		"5 more are initial and were left out; name them to read them.\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, gone := range []string{"LV_EMPTY", "LV_COUNT", "LV_AMOUNT", "LV_DATE", "LT_NONE"} {
		if strings.Contains(got, gone) {
			t.Errorf("%s is initial and should be left out:\n%s", gone, got)
		}
	}
	if lines := strings.Count(got, "\n"); lines != 3 {
		t.Errorf("want 2 variable lines and the count line, got %d lines:\n%s", lines, got)
	}

	if got := FormatLocals([]adt.DebugVariable{{Name: "LV_X", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "4"}}); strings.Contains(got, "initial") {
		t.Errorf("nothing was left out, nothing should be said about it:\n%s", got)
	}
	if got := FormatLocals(nil); got != "no variables at this stop" {
		t.Errorf("no locals: %q", got)
	}
}

// Named variables: every one is shown, initial or not, and one SAP did not
// return says so instead of vanishing.
func TestFormatNamedVariablesReportsTheMissingOnes(t *testing.T) {
	vars := []adt.DebugVariable{
		{ID: "LV_COUNT", Name: "LV_COUNT", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "0"},
		{ID: "SY-SUBRC", Name: "SY-SUBRC", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "4"},
	}
	got := FormatNamedVariables([]string{"sy-subrc", "STR_TAB[1]", "LV_COUNT"}, vars)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want one line per name, got:\n%s", got)
	}
	if !strings.HasPrefix(lines[0], "SY-SUBRC") || !strings.HasSuffix(lines[0], "4") {
		t.Errorf("line 1 should be SY-SUBRC: %q", lines[0])
	}
	if lines[1] != "STR_TAB[1]  (not found: no such variable or line)" {
		t.Errorf("line 2: %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], "LV_COUNT") || !strings.HasSuffix(lines[2], "0") {
		t.Errorf("a named initial variable is shown: %q", lines[2])
	}

	// Nothing came back at all.
	got = FormatNamedVariables([]string{"STR_TAB[1]"}, nil)
	if got != "STR_TAB[1]  (not found: no such variable or line)\n" {
		t.Errorf("empty answer: %q", got)
	}
}

func stackOf(entries ...adt.DebugStackEntry) *adt.DebugStackInfo {
	return &adt.DebugStackInfo{Stack: entries}
}

var (
	frameTop     = adt.DebugStackEntry{StackPosition: 1, ProgramName: "ZDEMO", IncludeName: "ZDEMO", Line: 26, EventType: "EVENT", EventName: "START-OF-SELECTION"}
	frameTopNext = adt.DebugStackEntry{StackPosition: 1, ProgramName: "ZDEMO", IncludeName: "ZDEMO", Line: 27, EventType: "EVENT", EventName: "START-OF-SELECTION"}
	frameSystem  = adt.DebugStackEntry{StackPosition: 1, ProgramName: "SAPMSSY0", IncludeName: "SAPMSSY0", Line: 6, EventType: "MODULE", EventName: "%_IMODE"}
	frameForm    = adt.DebugStackEntry{StackPosition: 2, ProgramName: "ZDEMO", IncludeName: "ZDEMO_F01", Line: 53, EventType: "FORM", EventName: "MAIN"}
)

// SAP's own positions repeat across stack types; the printed numbers are by
// position, unique, top highest.
func TestFormatStackNumbersByPosition(t *testing.T) {
	info := stackOf(frameTop, frameForm, frameSystem)
	info.DebugCursorStackIndex = 1
	want := "→ [3] ZDEMO:26 EVENT START-OF-SELECTION\n" +
		"  [2] ZDEMO_F01:53 (ZDEMO) FORM MAIN\n" +
		"  [1] SAPMSSY0:6 MODULE %_IMODE\n"
	if got := FormatStack(info); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A namespace's slashes used to run into the separator of program and
// include: /1BCDWB/SAPLSF00000417//1BCDWB/LSF00000417F01:918.
func TestFramePlaceIsUnambiguousWithNamespaces(t *testing.T) {
	for _, c := range []struct {
		program, include string
		line             int
		want             string
	}{
		{"/1BCDWB/SAPLSF00000417", "/1BCDWB/LSF00000417F01", 918, "/1BCDWB/LSF00000417F01:918 (/1BCDWB/SAPLSF00000417)"},
		{"ZDEMO", "ZDEMO", 26, "ZDEMO:26"},
		{"ZDEMO  ", "zdemo", 26, "ZDEMO:26"},
		{"/1BCDWB/SAPLSF00000417", "", 5, "/1BCDWB/SAPLSF00000417:5"},
		{"", "ZDEMO_F01", 7, "ZDEMO_F01:7"},
		{"SAPMSSY0", "1000", 6, "1000:6 (SAPMSSY0)"},
	} {
		if got := FramePlace(c.program, c.include, c.line); got != c.want {
			t.Errorf("FramePlace(%q, %q, %d) = %q, want %q", c.program, c.include, c.line, got, c.want)
		}
	}
	e := adt.DebugStackEntry{ProgramName: "/1BCDWB/SAPLSF00000417", IncludeName: "/1BCDWB/LSF00000417F01", Line: 918, EventType: "FORM", EventName: "%WRITE_BOOKINGS"}
	if got := stackLine(e, 23, false); got != "  [23] /1BCDWB/LSF00000417F01:918 (/1BCDWB/SAPLSF00000417) FORM %WRITE_BOOKINGS\n" {
		t.Errorf("stackLine = %q", got)
	}
	if got := stackLine(adt.DebugStackEntry{ProgramName: "ZDEMO", IncludeName: "ZDEMO", Line: 1}, 1, false); got != "  [1] ZDEMO:1\n" {
		t.Errorf("a frame without an event keeps no trailing blanks: %q", got)
	}
}

func TestFormatStackStepPrintsOnlyTheTopWhenNothingBelowMoved(t *testing.T) {
	prev := stackOf(frameTop, frameForm, frameSystem)
	cur := stackOf(frameTopNext, frameForm, frameSystem)
	want := "  [3] ZDEMO:27 EVENT START-OF-SELECTION\n" +
		"  (2 frames below unchanged; GET_STACK lists them)\n"
	if got := FormatStackStep(prev, cur); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// The top line is exactly FormatStack's first line.
	if full := FormatStack(cur); !strings.HasPrefix(full, strings.SplitAfter(want, "\n")[0]) {
		t.Errorf("the compact top line differs from the full stack's:\n%s", full)
	}
	// Nothing moved at all: the top is still printed.
	if got := FormatStackStep(cur, cur); got != want {
		t.Errorf("an unchanged stack:\n%s", got)
	}
}

// A call, a return and a step that moved a frame below print only the frames
// above the bottom part both stacks share, numbered as in the full stack.
func TestFormatStackStepPrintsOnlyTheFramesAboveTheSharedBottom(t *testing.T) {
	cases := map[string]struct {
		prev, cur *adt.DebugStackInfo
		want      string
		move      string
	}{
		"a call": {
			stackOf(frameTop, frameSystem), stackOf(frameForm, frameTop, frameSystem),
			"  [3] ZDEMO_F01:53 (ZDEMO) FORM MAIN\n  (2 frames below unchanged; GET_STACK lists them)\n", "entered",
		},
		"a return": {
			stackOf(frameForm, frameTop, frameSystem), stackOf(frameTopNext, frameSystem),
			"  [2] ZDEMO:27 EVENT START-OF-SELECTION\n  (1 frames below unchanged; GET_STACK lists them)\n", "returned",
		},
		"a return to the call line": {
			stackOf(frameForm, frameTop, frameSystem), stackOf(frameTop, frameSystem),
			"  [2] ZDEMO:26 EVENT START-OF-SELECTION\n  (1 frames below unchanged; GET_STACK lists them)\n", "returned",
		},
		"a frame below moved": {
			stackOf(frameForm, frameTop, frameSystem), stackOf(frameForm, frameTopNext, frameSystem),
			"  [3] ZDEMO_F01:53 (ZDEMO) FORM MAIN\n  [2] ZDEMO:27 EVENT START-OF-SELECTION\n  (1 frames below unchanged; GET_STACK lists them)\n", "",
		},
	}
	for name, c := range cases {
		if got := FormatStackStep(c.prev, c.cur); got != c.want {
			t.Errorf("%s:\n got:\n%s\nwant:\n%s", name, got, c.want)
		}
		if got := StackMove(c.prev, c.cur); got != c.move {
			t.Errorf("%s: StackMove = %q, want %q", name, got, c.move)
		}
	}
}

func TestFormatStackStepPrintsTheWholeStackOtherwise(t *testing.T) {
	cases := map[string]struct{ prev, cur *adt.DebugStackInfo }{
		"no earlier stack": {nil, stackOf(frameTopNext, frameSystem)},
		"nothing shared":   {stackOf(frameTop), stackOf(frameForm, frameSystem)},
		"one frame":        {stackOf(frameTop), stackOf(frameTopNext)},
	}
	for name, c := range cases {
		got := FormatStackStep(c.prev, c.cur)
		if got != FormatStack(c.cur) {
			t.Errorf("%s: want the full stack, got:\n%s", name, got)
		}
		if strings.Contains(got, "unchanged") {
			t.Errorf("%s: compacted:\n%s", name, got)
		}
		if m := StackMove(c.prev, c.cur); m != "" {
			t.Errorf("%s: StackMove = %q, want none", name, m)
		}
	}
}

// The live case: a Smart Form's generated code under a harness, 22 frames.
// Entering a FORM prints one frame, not 23.
func TestFormatStackStepDeepStackEnteringABlock(t *testing.T) {
	// SAP's positions start at 1; a cursor index of 0 (the zero value of the
	// test stacks) then marks no frame.
	var below []adt.DebugStackEntry
	for i := 0; i < 21; i++ {
		below = append(below, adt.DebugStackEntry{StackPosition: 21 - i, ProgramName: fmt.Sprintf("ZDEMO_HARNESS%02d", i), IncludeName: fmt.Sprintf("ZDEMO_HARNESS%02d", i), Line: 10 + i, EventType: "METHOD", EventName: "RUN"})
	}
	caller := adt.DebugStackEntry{StackPosition: 22, ProgramName: "/1BCDWB/SAPLSF00000417", IncludeName: "/1BCDWB/LSF00000417U01", Line: 423, EventType: "FUNCTION", EventName: "/1BCDWB/SF00000417"}
	callee := adt.DebugStackEntry{StackPosition: 23, ProgramName: "/1BCDWB/SAPLSF00000417", IncludeName: "/1BCDWB/LSF00000417F01", Line: 918, EventType: "FORM", EventName: "%WINDOW1"}
	prev := stackOf(append([]adt.DebugStackEntry{caller}, below...)...)
	cur := stackOf(append([]adt.DebugStackEntry{callee, caller}, below...)...)
	want := "  [23] /1BCDWB/LSF00000417F01:918 (/1BCDWB/SAPLSF00000417) FORM %WINDOW1\n" +
		"  (22 frames below unchanged; GET_STACK lists them)\n"
	if got := FormatStackStep(prev, cur); got != want {
		t.Errorf("entering:\n%s\nwant:\n%s", got, want)
	}
	if m := StackMove(prev, cur); m != "entered" {
		t.Errorf("StackMove = %q", m)
	}
	// And back out of it, the caller one line on.
	back := caller
	back.Line = 424
	ret := stackOf(append([]adt.DebugStackEntry{back}, below...)...)
	want = "  [22] /1BCDWB/LSF00000417U01:424 (/1BCDWB/SAPLSF00000417) FUNCTION /1BCDWB/SF00000417\n" +
		"  (21 frames below unchanged; GET_STACK lists them)\n"
	if got := FormatStackStep(cur, ret); got != want {
		t.Errorf("returning:\n%s\nwant:\n%s", got, want)
	}
	if m := StackMove(cur, ret); m != "returned" {
		t.Errorf("StackMove = %q", m)
	}
}

// Short names get short columns: the list is sized to what it holds, and a
// line of a value of several lines stays under the value column.
func TestFormatVariablesSizesColumnsAndIndentsLines(t *testing.T) {
	vars := []adt.DebugVariable{
		{Name: "LV_A", DeclaredTypeName: "I", MetaType: adt.DebugMetaTypeSimple, Value: "1"},
		{Name: "LV_TEXT", DeclaredTypeName: "STRING", MetaType: adt.DebugMetaTypeSimple, Value: "first\r\nsecond  "},
		{ID: "LS_ROW", Name: "<FS>", DeclaredTypeName: "TY_ROW", MetaType: adt.DebugMetaTypeStructure},
	}
	got := FormatVariables(vars)
	want := "LV_A     I       1\n" +
		"LV_TEXT  STRING  first\n" +
		"                 second\n" +
		"<FS>     TY_ROW  {…} → LS_ROW\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// "…(truncated)" is about a value the line shows; a composite shows none.
func TestTruncatedIsNotSaidOfAComposite(t *testing.T) {
	vars := []adt.DebugVariable{
		{ID: "CUSTOMER", Name: "CUSTOMER", DeclaredTypeName: "SCUSTOM", MetaType: adt.DebugMetaTypeStructure, IsValueIncomplete: true},
		{ID: "L_SUMS", Name: "L_SUMS", DeclaredTypeName: "TY_SUMS", MetaType: adt.DebugMetaTypeStructure},
		{ID: "LV_LONG", Name: "LV_LONG", DeclaredTypeName: "STRING", MetaType: adt.DebugMetaTypeString, Value: "abc", IsValueIncomplete: true},
	}
	got := FormatVariables(vars)
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if !strings.HasSuffix(lines[0], "{…}") || !strings.HasSuffix(lines[1], "{…}") {
		t.Errorf("both structures read the same:\n%s", got)
	}
	if !strings.HasSuffix(lines[2], "abc …(truncated)") {
		t.Errorf("a cut string still says so: %q", lines[2])
	}
}

// A named structure lists its components one level deep, indented; a nested
// one shows the id to name it by; past the cap the rest is counted.
func TestFormatNamedVariablesExpandsStructures(t *testing.T) {
	vars := []adt.DebugVariable{
		{ID: "CUSTOMER", Name: "CUSTOMER", DeclaredTypeName: "SCUSTOM", MetaType: adt.DebugMetaTypeStructure, IsValueIncomplete: true},
		{ID: "LV_COUNT", Name: "LV_COUNT", DeclaredTypeName: "I", MetaType: adt.DebugMetaTypeSimple, Value: "3"},
		{ID: "BOOKINGS[1]", Name: "BOOKINGS[1]", DeclaredTypeName: "SBOOK", MetaType: adt.DebugMetaTypeStructure},
	}
	comps := map[string]Expansion{
		"CUSTOMER": {Vars: []adt.DebugVariable{
			{ID: "CUSTOMER-ID", Name: "ID", DeclaredTypeName: "S_CUSTOMER", MetaType: adt.DebugMetaTypeSimple, Value: "00000001"},
			{ID: "CUSTOMER-NAME", Name: "NAME", DeclaredTypeName: "S_CUSTNAME", MetaType: adt.DebugMetaTypeSimple, Value: "Demo Corp   "},
			{ID: "CUSTOMER-ADDR", Name: "ADDR", DeclaredTypeName: "TY_ADDR", MetaType: adt.DebugMetaTypeStructure},
		}},
		"BOOKINGS[1]": {Vars: []adt.DebugVariable{
			// SAP may name a component by its whole path.
			{ID: "BOOKINGS[1]-CARRID", Name: "BOOKINGS[1]-CARRID", DeclaredTypeName: "S_CARR_ID", MetaType: adt.DebugMetaTypeSimple, Value: "LH"},
		}},
	}
	got := FormatNamedVariablesExpanded([]string{"CUSTOMER", "LV_COUNT", "BOOKINGS[1]"}, vars, comps)
	want := "CUSTOMER     SCUSTOM  {…}\n" +
		"  ID    S_CUSTOMER  00000001\n" +
		"  NAME  S_CUSTNAME  Demo Corp\n" +
		"  ADDR  TY_ADDR     {…} → CUSTOMER-ADDR\n" +
		"LV_COUNT     I        3\n" +
		"BOOKINGS[1]  SBOOK    {…}\n" +
		"  CARRID  S_CARR_ID  LH\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// Without expansions it is FormatNamedVariables, unchanged.
	if FormatNamedVariables([]string{"LV_COUNT"}, vars[1:2]) != FormatNamedVariablesExpanded([]string{"LV_COUNT"}, vars[1:2], nil) {
		t.Error("FormatNamedVariables changed")
	}
}

func TestFormatNamedVariablesCapsComponents(t *testing.T) {
	var many []adt.DebugVariable
	for i := 1; i <= maxComponentsShown+7; i++ {
		many = append(many, adt.DebugVariable{ID: fmt.Sprintf("LS_BIG-F%02d", i), Name: fmt.Sprintf("F%02d", i), MetaType: adt.DebugMetaTypeSimple, Value: "x"})
	}
	vars := []adt.DebugVariable{{ID: "LS_BIG", Name: "LS_BIG", MetaType: adt.DebugMetaTypeStructure}}
	got := FormatNamedVariablesExpanded([]string{"LS_BIG"}, vars, map[string]Expansion{"LS_BIG": {Vars: many}})
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != 1+maxComponentsShown+1 {
		t.Fatalf("want the line, %d components and the count; got %d lines:\n%s", maxComponentsShown, len(lines), got)
	}
	if last := lines[len(lines)-1]; last != "  … 7 more components; name one (LS_BIG-…) to read it." {
		t.Errorf("last line: %q", last)
	}
	if strings.Contains(got, "F41") {
		t.Error("a component past the cap is shown")
	}

	failed := FormatNamedVariablesExpanded([]string{"LS_BIG"}, vars, map[string]Expansion{"LS_BIG": {Err: fmt.Errorf("boom")}})
	if !strings.HasSuffix(failed, "\n  (components could not be read: boom)\n") {
		t.Errorf("a failed expansion: %q", failed)
	}
}

// Locals head as "Locals of the stopped frame"; a frame without a locals root
// says so and names what it shows instead.
func TestFormatFrameVariablesHeadings(t *testing.T) {
	lv := adt.DebugVariable{ID: "LV_A", Name: "LV_A", DeclaredTypeName: "I", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "1"}
	initial := adt.DebugVariable{ID: "LV_Z", Name: "LV_Z", DeclaredTypeName: "I", MetaType: adt.DebugMetaTypeSimple, TechnicalType: "I", Value: "0"}

	got := FormatFrameVariables(&FrameVariables{Locals: true, Groups: []VariableGroup{{Root: "@LOCALS", Vars: []adt.DebugVariable{lv, initial}}}}, "ZDEMO")
	want := "Locals of the stopped frame:\n\nLV_A  I  1\n1 more are initial and were left out; name them to read them.\n"
	if got != want {
		t.Errorf("locals:\n%q\nwant\n%q", got, want)
	}

	got = FormatFrameVariables(&FrameVariables{Groups: []VariableGroup{{Root: "@GLOBALS", Vars: []adt.DebugVariable{lv}}}}, "/1BCDWB/SAPLSF00000417")
	want = "No locals in this frame (SAP offers no @LOCALS root here). Instead:\n\nGlobals of /1BCDWB/SAPLSF00000417:\n\nLV_A  I  1\n"
	if got != want {
		t.Errorf("globals:\n%q\nwant\n%q", got, want)
	}

	got = FormatFrameVariables(&FrameVariables{Groups: []VariableGroup{
		{Root: "@PARAMETERS", Vars: []adt.DebugVariable{lv}},
		{Root: "@GLOBALS", Vars: []adt.DebugVariable{initial}},
	}}, "")
	want = "No locals in this frame (SAP offers no @LOCALS root here). Instead:\n\n" +
		"Parameters of the stopped frame:\n\nLV_A  I  1\n\n" +
		"Globals:\n\n1 more are initial and were left out; name them to read them.\n"
	if got != want {
		t.Errorf("parameters and globals:\n%q\nwant\n%q", got, want)
	}

	if got := FormatFrameVariables(&FrameVariables{Locals: true}, ""); got != "Locals of the stopped frame:\n\nno variables at this stop" {
		t.Errorf("empty locals: %q", got)
	}
}

func TestGroupByRootSortsByHierarchy(t *testing.T) {
	info := &adt.DebugChildVariablesInfo{
		Hierarchies: []adt.DebugVariableHierarchy{
			{ParentID: "@GLOBALS", ChildID: "GV_A"},
			{ParentID: "@PARAMETERS", ChildID: "P_X"},
		},
		Variables: []adt.DebugVariable{{ID: "GV_A"}, {ID: "P_X"}, {ID: "STRAY"}},
	}
	got := groupByRoot([]string{"@PARAMETERS", "@GLOBALS"}, info)
	if len(got) != 3 || got[0].Root != "@PARAMETERS" || got[0].Vars[0].ID != "P_X" ||
		got[1].Root != "@GLOBALS" || got[1].Vars[0].ID != "GV_A" || got[2].Root != "" || got[2].Vars[0].ID != "STRAY" {
		t.Errorf("got %+v", got)
	}
	if one := groupByRoot([]string{"@LOCALS"}, info); len(one) != 1 || len(one[0].Vars) != 3 {
		t.Errorf("one root: %+v", one)
	}
}
