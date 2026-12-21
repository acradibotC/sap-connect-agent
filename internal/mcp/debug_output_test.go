package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
)

// A fake ADT for the debugger's answers: the breakpoint set, the stack, a step
// and the variables, each settable by the test.
type fakeDebugADT struct {
	mu          sync.Mutex
	breakpoints string // the answer to the breakpoint POST
	stack       string // the stack document
	variables   string // the getVariables answer
	// children answers getChildVariables for the parents asked; nil answers
	// with an empty body.
	children func(parents []string) string
}

var parentIDRe = regexp.MustCompile(`<PARENT_ID>([^<]*)</PARENT_ID>`)

func (f *fakeDebugADT) set(fn func(*fakeDebugADT)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func debugOutputServer(t *testing.T) (*Server, *fakeDebugADT) {
	t.Helper()
	fake := &fakeDebugADT{}
	sap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-CSRF-Token", "token-1234567890")
		fake.mu.Lock()
		defer fake.mu.Unlock()
		switch {
		case r.URL.Path == "/sap/bc/adt/debugger/breakpoints" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(fake.breakpoints))
		case r.URL.Path == "/sap/bc/adt/debugger/stack":
			_, _ = w.Write([]byte(fake.stack))
		case r.URL.Path == "/sap/bc/adt/debugger" && r.URL.Query().Get("method") == "getVariables":
			_, _ = w.Write([]byte(fake.variables))
		case r.URL.Path == "/sap/bc/adt/debugger" && r.URL.Query().Get("method") == "getChildVariables":
			body, _ := io.ReadAll(r.Body)
			var parents []string
			for _, m := range parentIDRe.FindAllStringSubmatch(string(body), -1) {
				parents = append(parents, m[1])
			}
			if fake.children != nil {
				_, _ = w.Write([]byte(fake.children(parents)))
			}
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(sap.Close)
	s := NewServer(&Config{BaseURL: sap.URL, Client: "001", Username: "TESTUSER", Password: "secret"})
	t.Cleanup(func() { _ = s.closeDebugSession(context.Background()) })
	return s, fake
}

const bpNS = `<?xml version="1.0" encoding="utf-8"?><dbg:breakpoints xmlns:dbg="http://www.sap.com/adt/debugger" xmlns:adtcore="http://www.sap.com/adt/core">`

func stackDoc(frames ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?><dbg:stack xmlns:dbg="http://www.sap.com/adt/debugger">` +
		strings.Join(frames, "") + `</dbg:stack>`
}

func frame(pos int, program, include string, line int, eventType, eventName string) string {
	return fmt.Sprintf(`<stackEntry stackPosition="%d" stackType="ABAP" programName="%s" includeName="%s" line="%d" eventType="%s" eventName="%s"/>`,
		pos, program, include, line, eventType, eventName)
}

// SET_BREAKPOINT answers in a line, not with the whole set; the hint about
// catching is there only while nothing catches.
func TestSetBreakpointAnswersInOneLine(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.breakpoints = bpNS + `<breakpoint kind="statement" id="KIND=1.STMT=SELECT" statement="SELECT"/></dbg:breakpoints>`
	})
	ctx := context.Background()
	res, _ := s.handleSetBreakpoint(ctx, runRequest(map[string]any{"kind": "statement", "statement": "SELECT"}))
	text := resultText(res)
	if res.IsError {
		t.Fatalf("error: %s", text)
	}
	first := strings.SplitN(text, "\n", 2)[0]
	if first != "Breakpoint set on statement SELECT (id KIND=1.STMT=SELECT). 1 registered; GET_BREAKPOINTS lists them." {
		t.Errorf("first line: %q", first)
	}
	if !strings.Contains(text, "ANOTHER session") {
		t.Errorf("nothing is catching, so the hint belongs here:\n%s", text)
	}
	if strings.Count(text, "\n") > 1 {
		t.Errorf("want at most two lines:\n%s", text)
	}

	// With a debuggee attached, the hint is noise.
	sess, err := s.debugger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sess.setAttached(true)
	res, _ = s.handleSetBreakpoint(ctx, runRequest(map[string]any{"kind": "statement", "statement": "SELECT"}))
	if text := resultText(res); strings.Contains(text, "ANOTHER session") || strings.Contains(text, "\n") {
		t.Errorf("attached: want one line without the hint:\n%s", text)
	}
	sess.setAttached(false)

	// And so it is while a listener waits.
	sess.beginCatch()
	res, _ = s.handleSetBreakpoint(ctx, runRequest(map[string]any{"kind": "statement", "statement": "SELECT"}))
	sess.endCatch(false)
	if text := resultText(res); strings.Contains(text, "ANOTHER session") {
		t.Errorf("listening: the hint is noise:\n%s", text)
	}
}

// A refusal keeps SAP's reason and drops the list.
func TestSetBreakpointRefusalKeepsTheReason(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.breakpoints = bpNS + `<breakpoint kind="statement" errorMessage="Cannot create a breakpoint at this position"/></dbg:breakpoints>`
	})
	res, _ := s.handleSetBreakpoint(context.Background(), runRequest(map[string]any{"kind": "statement", "statement": "SELECT"}))
	text := resultText(res)
	if !res.IsError {
		t.Fatalf("a refusal is an error: %s", text)
	}
	want := "SAP refused the breakpoint: Cannot create a breakpoint at this position\n0 registered; GET_BREAKPOINTS lists them."
	if text != want {
		t.Errorf("got:\n%s\nwant:\n%s", text, want)
	}
}

func TestDeleteBreakpointAnswersInOneLine(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.breakpoints = bpNS +
			`<breakpoint kind="statement" id="BP1" statement="SELECT"/>` +
			`<breakpoint kind="exception" id="BP2" exceptionClass="CX_SY_ZERODIVIDE"/></dbg:breakpoints>`
	})
	ctx := context.Background()
	if res, _ := s.handleSetBreakpoint(ctx, runRequest(map[string]any{"kind": "exception", "exception": "CX_SY_ZERODIVIDE"})); res.IsError {
		t.Fatal(resultText(res))
	}
	fake.set(func(f *fakeDebugADT) {
		f.breakpoints = bpNS + `<breakpoint kind="exception" id="BP2" exceptionClass="CX_SY_ZERODIVIDE"/></dbg:breakpoints>`
	})
	res, _ := s.handleDeleteBreakpoint(ctx, runRequest(map[string]any{"breakpoint_id": "BP1"}))
	if text := resultText(res); res.IsError || text != "Breakpoint BP1 removed. 1 registered." {
		t.Errorf("got %q (error=%v)", text, res.IsError)
	}
}

// After GET_STACK, a step within the same routine prints the top frame and one
// line for the rest; a call prints everything; numbering is by position.
func TestStepPrintsOnlyWhatChanged(t *testing.T) {
	s, fake := debugOutputServer(t)
	system := frame(1, "SAPMSSY0", "SAPMSSY0", 6, "MODULE", "%_IMODE")
	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(1, "ZDEMO", "ZDEMO", 26, "EVENT", "START-OF-SELECTION"), system)
	})
	ctx := context.Background()
	res, _ := s.handleDebuggerGetStack(ctx, runRequest(nil))
	if want := "  [2] ZDEMO:26 EVENT START-OF-SELECTION\n  [1] SAPMSSY0:6 MODULE %_IMODE\n"; resultText(res) != want {
		t.Fatalf("GET_STACK:\n%s\nwant:\n%s", resultText(res), want)
	}

	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(1, "ZDEMO", "ZDEMO", 27, "EVENT", "START-OF-SELECTION"), system)
	})
	res, _ = s.handleDebuggerStep(ctx, runRequest(map[string]any{"step_type": "stepOver"}))
	want := "stepOver executed.\n\n  [2] ZDEMO:27 EVENT START-OF-SELECTION\n  (1 frames below unchanged; GET_STACK lists them)\n"
	if got := resultText(res); got != want {
		t.Errorf("compact step:\n%s\nwant:\n%s", got, want)
	}

	// A call: only the new frame, the frames under it are the ones printed
	// last; the first line says the step entered something.
	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(2, "ZDEMO", "ZDEMO_F01", 53, "FORM", "MAIN"),
			frame(1, "ZDEMO", "ZDEMO", 27, "EVENT", "START-OF-SELECTION"), system)
	})
	res, _ = s.handleDebuggerStep(ctx, runRequest(map[string]any{"step_type": "stepInto"}))
	want = "stepInto executed (entered).\n\n" +
		"  [3] ZDEMO_F01:53 (ZDEMO) FORM MAIN\n" +
		"  (2 frames below unchanged; GET_STACK lists them)\n"
	if got := resultText(res); got != want {
		t.Errorf("step into a call:\n%s\nwant:\n%s", got, want)
	}

	// A step in the called routine compares with the stack printed last.
	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(2, "ZDEMO", "ZDEMO_F01", 54, "FORM", "MAIN"),
			frame(1, "ZDEMO", "ZDEMO", 27, "EVENT", "START-OF-SELECTION"), system)
	})
	res, _ = s.handleDebuggerStep(ctx, runRequest(map[string]any{"step_type": "stepOver"}))
	want = "stepOver executed.\n\n  [3] ZDEMO_F01:54 (ZDEMO) FORM MAIN\n  (2 frames below unchanged; GET_STACK lists them)\n"
	if got := resultText(res); got != want {
		t.Errorf("step within the call:\n%s\nwant:\n%s", got, want)
	}

	// A return: the caller at its new line, and the frame under it counted.
	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(1, "ZDEMO", "ZDEMO", 28, "EVENT", "START-OF-SELECTION"), system)
	})
	res, _ = s.handleDebuggerStep(ctx, runRequest(map[string]any{"step_type": "stepReturn"}))
	want = "stepReturn executed (returned).\n\n  [2] ZDEMO:28 EVENT START-OF-SELECTION\n  (1 frames below unchanged; GET_STACK lists them)\n"
	if got := resultText(res); got != want {
		t.Errorf("step out of the call:\n%s\nwant:\n%s", got, want)
	}

	// GET_STACK still lists every frame.
	res, _ = s.handleDebuggerGetStack(ctx, runRequest(nil))
	if want := "  [2] ZDEMO:28 EVENT START-OF-SELECTION\n  [1] SAPMSSY0:6 MODULE %_IMODE\n"; resultText(res) != want {
		t.Errorf("GET_STACK after the steps:\n%s\nwant:\n%s", resultText(res), want)
	}
}

func childXML(hier []string, vars ...string) string {
	return variablesNS[:strings.Index(variablesNS, "<DATA>")] + `<DATA><HIERARCHIES>` + strings.Join(hier, "") +
		`</HIERARCHIES><VARIABLES>` + strings.Join(vars, "") + `</VARIABLES></DATA></asx:values></asx:abap>`
}

func hierLine(parent, child string) string {
	return `<STPDA_ADT_VARIABLE_HIERARCHY><PARENT_ID>` + parent + `</PARENT_ID><CHILD_ID>` + child +
		`</CHILD_ID><CHILD_NAME>` + child + `</CHILD_NAME></STPDA_ADT_VARIABLE_HIERARCHY>`
}

func varXML(id, name, typ, meta, value string, incomplete bool) string {
	inc := ""
	if incomplete {
		inc = "<IS_VALUE_INCOMPLETE>X</IS_VALUE_INCOMPLETE>"
	}
	return `<STPDA_ADT_VARIABLE><ID>` + id + `</ID><NAME>` + name + `</NAME><DECLARED_TYPE_NAME>` + typ +
		`</DECLARED_TYPE_NAME><META_TYPE>` + meta + `</META_TYPE><VALUE>` + value + `</VALUE><TECHNICAL_TYPE>` + typ +
		`</TECHNICAL_TYPE>` + inc + `</STPDA_ADT_VARIABLE>`
}

// A named structure is listed with its components; a composite is never
// called truncated.
func TestGetVariablesExpandsANamedStructure(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.variables = variablesNS +
			varXML("CUSTOMER", "CUSTOMER", "SCUSTOM", "structure", "", true) +
			varXML("LV_COUNT", "LV_COUNT", "I", "simple", "3", false) +
			`</DATA></asx:values></asx:abap>`
		f.children = func(parents []string) string {
			if len(parents) == 1 && parents[0] == "CUSTOMER" {
				return childXML([]string{hierLine("CUSTOMER", "CUSTOMER-ID"), hierLine("CUSTOMER", "CUSTOMER-NAME")},
					varXML("CUSTOMER-ID", "ID", "N", "simple", "00000001", false),
					varXML("CUSTOMER-NAME", "NAME", "C", "simple", "Demo Corp  ", false))
			}
			return ""
		}
	})
	res, _ := s.handleDebuggerGetVariables(context.Background(), runRequest(map[string]any{"names": []any{"CUSTOMER", "LV_COUNT"}}))
	got := resultText(res)
	if res.IsError {
		t.Fatal(got)
	}
	want := "CUSTOMER  SCUSTOM  {…}\n" +
		"  ID    N  00000001\n" +
		"  NAME  C  Demo Corp\n" +
		"LV_COUNT  I        3\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A FORM without locals: @ROOT offers @PARAMETERS and @GLOBALS and no
// @LOCALS, and the answer says so instead of calling the globals locals.
func TestGetVariablesSaysWhenAFrameHasNoLocals(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(2, "/1BCDWB/SAPLSF00000417", "/1BCDWB/LSF00000417F01", 918, "FORM", "%WINDOW1"),
			frame(1, "SAPMSSY0", "SAPMSSY0", 6, "MODULE", "%_IMODE"))
		f.children = func(parents []string) string {
			if len(parents) == 1 && parents[0] == "@ROOT" {
				return childXML([]string{hierLine("@ROOT", "@PARAMETERS"), hierLine("@ROOT", "@GLOBALS")})
			}
			return childXML([]string{hierLine("@PARAMETERS", "P_X"), hierLine("@GLOBALS", "GV_TEXT"), hierLine("@GLOBALS", "GV_ZERO")},
				varXML("P_X", "P_X", "I", "simple", "7", false),
				varXML("GV_TEXT", "GV_TEXT", "STRING", "string", "hello", false),
				varXML("GV_ZERO", "GV_ZERO", "I", "simple", "0", false))
		}
	})
	ctx := context.Background()
	if res, _ := s.handleDebuggerGetStack(ctx, runRequest(nil)); res.IsError {
		t.Fatal(resultText(res))
	}
	res, _ := s.handleDebuggerGetVariables(ctx, runRequest(nil))
	got := resultText(res)
	want := "No locals in this frame (SAP offers no @LOCALS root here). Instead:\n\n" +
		"Parameters of the stopped frame:\n\nP_X  I  7\n\n" +
		"Globals of /1BCDWB/SAPLSF00000417:\n\nGV_TEXT  STRING  hello\n" +
		"1 more are initial and were left out; name them to read them.\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// With @LOCALS, the heading is the one it always was.
	fake.set(func(f *fakeDebugADT) {
		f.children = func(parents []string) string {
			if parents[0] == "@ROOT" {
				return childXML([]string{hierLine("@ROOT", "@LOCALS"), hierLine("@ROOT", "@GLOBALS")})
			}
			return childXML(nil, varXML("LV_A", "LV_A", "I", "simple", "1", false))
		}
	})
	res, _ = s.handleDebuggerGetVariables(ctx, runRequest(nil))
	if got := resultText(res); got != "Locals of the stopped frame:\n\nLV_A  I  1\n" {
		t.Errorf("locals: %q", got)
	}
}

// A fresh catch forgets the stack printed before it: the first step after it
// prints in full even if the frames happen to match.
func TestNewCatchForgetsTheLastStack(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.stack = stackDoc(frame(1, "ZDEMO", "ZDEMO", 26, "EVENT", "START-OF-SELECTION"),
			frame(1, "SAPMSSY0", "SAPMSSY0", 6, "MODULE", "%_IMODE"))
	})
	ctx := context.Background()
	if res, _ := s.handleDebuggerGetStack(ctx, runRequest(nil)); res.IsError {
		t.Fatal(resultText(res))
	}
	sess, _ := s.debugger(ctx)
	sess.beginCatch()
	sess.endCatch(false)
	res, _ := s.handleDebuggerStep(ctx, runRequest(map[string]any{"step_type": "stepOver"}))
	if got := resultText(res); strings.Contains(got, "unchanged") {
		t.Errorf("compacted against a stack from before the catch:\n%s", got)
	}
}

const variablesNS = `<?xml version="1.0" encoding="utf-8"?><asx:abap xmlns:asx="http://www.sap.com/abapxml" version="1.0"><asx:values><DATA>`

// A named variable SAP has no answer for is reported, not dropped.
func TestGetVariablesReportsANameNotFound(t *testing.T) {
	s, fake := debugOutputServer(t)
	fake.set(func(f *fakeDebugADT) {
		f.variables = variablesNS +
			`<STPDA_ADT_VARIABLE><ID>LV_COUNT</ID><NAME>LV_COUNT</NAME><DECLARED_TYPE_NAME>I</DECLARED_TYPE_NAME>` +
			`<META_TYPE>simple</META_TYPE><VALUE>0</VALUE><TECHNICAL_TYPE>I</TECHNICAL_TYPE></STPDA_ADT_VARIABLE>` +
			`</DATA></asx:values></asx:abap>`
	})
	res, _ := s.handleDebuggerGetVariables(context.Background(), runRequest(map[string]any{"names": []any{"LV_COUNT", "STR_TAB[1]"}}))
	text := resultText(res)
	if res.IsError {
		t.Fatal(text)
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "LV_COUNT") || !strings.HasSuffix(lines[0], "  0") ||
		lines[1] != "STR_TAB[1]  (not found: no such variable or line)" {
		t.Errorf("got:\n%s", text)
	}
}

func TestRunOutcomeHeadAndText(t *testing.T) {
	var lines []string
	for i := 1; i <= 25; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	o := debugRunOutcome{output: strings.Join(lines, "\r\n")}

	head := o.head(detachOutputMaxLines)
	want := "it finished. Output:\n" + strings.Join(lines[:10], "\n") + "\n(… 15 more lines; RUN_RESULT shows all)"
	if head != want {
		t.Errorf("head:\n%s\nwant:\n%s", head, want)
	}
	if short := (debugRunOutcome{output: "one\ntwo"}).head(10); short != "it finished. Output:\none\ntwo" {
		t.Errorf("short output: %q", short)
	}
	if failed := (debugRunOutcome{err: errors.New("boom")}).head(10); failed != "it failed: boom" {
		t.Errorf("failed: %q", failed)
	}

	long := debugRunOutcome{output: strings.Repeat("x", 5000)}
	if got := long.text(runResultMaxChars); strings.Contains(got, "(cut)") || !strings.Contains(got, strings.Repeat("x", 5000)) {
		t.Error("RUN_RESULT cut 5000 characters of output")
	}
	if got := (debugRunOutcome{output: strings.Repeat("x", 9000)}).text(runResultMaxChars); !strings.HasSuffix(got, "…(cut)") ||
		strings.Count(got, "x") != runResultMaxChars {
		t.Errorf("RUN_RESULT past 8000 characters: %d x, tail %q", strings.Count(got, "x"), got[len(got)-10:])
	}
}

// DETACH shows how the run ended and the head of its output.
func TestDetachShowsTheHeadOfTheRunOutput(t *testing.T) {
	run := make(chan debugRunOutcome, 1)
	var lines []string
	for i := 1; i <= 12; i++ {
		lines = append(lines, fmt.Sprintf("row %d", i))
	}
	run <- debugRunOutcome{output: strings.Join(lines, "\n")}
	got := debugRunEnd(run)
	if !strings.Contains(got, "it finished. Output:\nrow 1\n") || !strings.Contains(got, "row 10\n(… 2 more lines; RUN_RESULT shows all)") ||
		strings.Contains(got, "row 11") {
		t.Errorf("got:\n%s", got)
	}
}

// RUN_RESULT shows up to 8000 characters, not the 2000 it used to.
func TestRunResultShowsLongOutput(t *testing.T) {
	lastDebugRun.Lock()
	saved := lastDebugRun.what
	savedEnded, savedOutcome := lastDebugRun.ended, lastDebugRun.outcome
	lastDebugRun.Unlock()
	t.Cleanup(func() {
		lastDebugRun.Lock()
		lastDebugRun.what, lastDebugRun.ended, lastDebugRun.outcome = saved, savedEnded, savedOutcome
		lastDebugRun.Unlock()
	})
	s := NewServer(&Config{BaseURL: "http://127.0.0.1:1", Client: "001", Username: "TESTUSER", Password: "secret"})
	s.setLastDebugRun("report ZDEMO", debugRunOutcome{output: strings.Repeat("y", 6000)})
	res, _ := s.handleDebuggerRunResult(context.Background(), runRequest(nil))
	if got := resultText(res); strings.Count(got, "y") != 6000 || strings.Contains(got, "(cut)") {
		t.Errorf("RUN_RESULT: %d characters of output, cut=%v", strings.Count(got, "y"), strings.Contains(got, "(cut)"))
	}
}

func TestSystemProgramHint(t *testing.T) {
	if got := systemProgramHint("zdemo"); got != "\nIf ZDEMO is a system program (TRDIR status S), the debugger does not stop in it." {
		t.Errorf("got %q", got)
	}
	if got := systemProgramHint(" "); got != "" {
		t.Errorf("no program, no hint: %q", got)
	}
}

func TestBreakpointSetLineNamesProgramAndLine(t *testing.T) {
	bp := adt.Breakpoint{Kind: adt.BreakpointKindLine, URI: "/sap/bc/adt/programs/programs/zdemo/source/main", Line: 29}
	args := map[string]any{"program": "zdemo", "line": float64(29)}
	set := []adt.Breakpoint{{ID: "BP1", Kind: adt.BreakpointKindStatement}, {ID: "BP2", Kind: adt.BreakpointKindLine, Line: 29}}
	if got := breakpointSetLine(bp, args, set); got != "Breakpoint set at ZDEMO line 29 (id BP2). 2 registered; GET_BREAKPOINTS lists them." {
		t.Errorf("got %q", got)
	}
	// SAP moved it to the next statement: say where it is, and what was asked.
	set[1].ActualLine = 31
	if got := breakpointSetLine(bp, args, set); got != "Breakpoint set at ZDEMO line 31 (asked for 29) (id BP2). 2 registered; GET_BREAKPOINTS lists them." {
		t.Errorf("moved: got %q", got)
	}
}

// SAP pads the fields of a stop; the line shows none of it.
func TestStopLineIsTrimmed(t *testing.T) {
	if got := stopWhat("PROG/P ", "ZDEMO_REPORT          "); got != "PROG/P ZDEMO_REPORT" {
		t.Errorf("stopWhat = %q", got)
	}
	if got := stopWhat("PROG/P ZDEMO_REPORT               ", "ZDEMO_REPORT"); got != "PROG/P ZDEMO_REPORT" {
		t.Errorf("stopWhat with the program in the kind = %q", got)
	}
	if got := stopPlace("ZDEMO_REPORT  ", "ZDEMO_REPORT  ", 12); got != "ZDEMO_REPORT:12" {
		t.Errorf("stopPlace main = %q", got)
	}
	if got := stopPlace("ZDEMO_REPORT", "ZDEMO_REPORT_F01 ", 7); got != "ZDEMO_REPORT_F01:7 (ZDEMO_REPORT)" {
		t.Errorf("stopPlace include = %q", got)
	}
}

// A cut output says it was cut and how much of it is shown.
func TestRunOutcomeSaysWhenItIsCut(t *testing.T) {
	out := strings.Repeat("line of output\n", 100)
	got := debugRunOutcome{output: out}.text(200)
	if !strings.Contains(got, "the rest is cut") || !strings.HasSuffix(got, "…(cut)") {
		t.Errorf("no cut note: %q", got)
	}
	if got := (debugRunOutcome{output: "short"}).text(200); strings.Contains(got, "cut") {
		t.Errorf("an output that fits must not be marked cut: %q", got)
	}
}
