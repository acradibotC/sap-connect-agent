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
	"time"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
)

// sapErrorPage is the shape of the page ICF answers a program that ends in an
// error message with: a style block, an inline logo, the message, a footer.
var sapErrorPage = `<!DOCTYPE HTML PUBLIC "-//W3C//DTD HTML 4.01 Transitional//EN">
<html><head><title>Application Server Error</title>
<META http-equiv="Content-Type" content="text/html; charset=UTF-8">
<style>body { background: #ffffff; font-family: Arial; } td.title { font-size: 20px; }</style>
</head><body>
<table class="centerText"><tr><td class="logo"><img src="data:image/png;base64,` + strings.Repeat("iVBORw0KGgoAAAANSUhEUgAA", 400) + `" alt="SAP Logo"></td></tr>
<tr><td class="title">500 SAP Internal Server Error</td></tr>
<tr><td class="detailText"><p>ERROR: Define an output device in your user master data (SSFCOMPOSER 010)
   (termination: ERROR_MESSAGE_STATE)</p></td></tr></table>
<div class="footer"><table><tr><td>Server time:&nbsp;2026-12-17&nbsp;10:00:00</td><td>&copy; 2001-2026, SAP SE</td></tr></table></div>
</body></html>`

const searchZDemo = `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/programs/zdemo" adtcore:type="PROG/P" adtcore:name="ZDEMO"/>
</adtcore:objectReferences>`

var postedBreakpointURI = regexp.MustCompile(`<breakpoint [^>]*adtcore:uri="([^"]*)"`)

// fakeRunSAP answers RUN's requests: the breakpoint set as SAP keeps it (a
// second breakpoint at a line already in the set is refused as "already
// existing"), a listener that ends once the program has run, and a program run
// whose answer the test sets.
type fakeRunSAP struct {
	mu      sync.Mutex
	ran     chan struct{} // closed by the next program run
	posts   [][]string    // the breakpoint URIs of each POST, in order
	runCode int
	runBody string
}

func (f *fakeRunSAP) lastPost() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.posts) == 0 {
		return nil
	}
	return f.posts[len(f.posts)-1]
}

func debugRunFailServer(t *testing.T, code int, body string) (*Server, *fakeRunSAP) {
	t.Helper()
	f := &fakeRunSAP{ran: make(chan struct{}), runCode: code, runBody: body}
	sap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-CSRF-Token", "token-1234567890")
		switch {
		case r.URL.Path == "/sap/bc/adt/repository/informationsystem/search":
			_, _ = w.Write([]byte(searchZDemo))
		case r.URL.Path == "/sap/bc/adt/debugger/breakpoints" && r.Method == http.MethodPost:
			posted, _ := io.ReadAll(r.Body)
			var uris []string
			var sb strings.Builder
			sb.WriteString(bpNS)
			seen := map[string]bool{}
			for _, m := range postedBreakpointURI.FindAllStringSubmatch(string(posted), -1) {
				uri := m[1]
				if seen[uri] {
					fmt.Fprintf(&sb, `<breakpoint kind="line" errorMessage="The breakpoint is already existing" adtcore:uri="%s"/>`, uri)
					continue
				}
				seen[uri] = true
				uris = append(uris, uri)
				fmt.Fprintf(&sb, `<breakpoint kind="line" id="BP:%s" adtcore:uri="%s"/>`, uri, uri)
			}
			sb.WriteString(`</dbg:breakpoints>`)
			f.mu.Lock()
			f.posts = append(f.posts, uris)
			f.mu.Unlock()
			_, _ = w.Write([]byte(sb.String()))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sap/bc/adt/debugger/listeners"):
			f.mu.Lock()
			ran := f.ran
			f.mu.Unlock()
			select {
			case <-ran:
			case <-time.After(5 * time.Second):
			}
			w.WriteHeader(http.StatusOK) // nobody stopped
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sap/bc/adt/programs/programrun/"):
			f.mu.Lock()
			close(f.ran)
			f.ran = make(chan struct{})
			code, body := f.runCode, f.runBody
			f.mu.Unlock()
			if code != http.StatusOK {
				w.Header().Set("Content-Type", "text/html")
			}
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(sap.Close)
	s := NewServer(&Config{BaseURL: sap.URL, Client: "001", Username: "TESTUSER", Password: "secret"})
	t.Cleanup(func() { _ = s.closeDebugSession(context.Background()) })
	old := debugRunLead
	debugRunLead = 50 * time.Millisecond
	t.Cleanup(func() { debugRunLead = old })
	return s, f
}

// A program that aborts before the breakpoint answers with SAP's sentence,
// not the 500 page; the breakpoint RUN set goes again, so the next RUN at the
// same line is not refused as "already existing".
func TestDebugRunFailureIsShortAndCleansItsBreakpoint(t *testing.T) {
	s, f := debugRunFailServer(t, http.StatusInternalServerError, sapErrorPage)
	args := map[string]any{"report": "ZSF_DEMO", "program": "ZDEMO", "line": float64(10), "timeout": float64(5)}
	res, err := s.handleDebuggerRun(context.Background(), runRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	text := resultText(res)
	if res.IsError {
		t.Fatalf("error: %s", text)
	}
	t.Log(text)
	want := "The program failed before reaching the breakpoint: 500 SAP Internal Server Error ERROR: Define an output device in your user master data (SSFCOMPOSER 010) (termination: ERROR_MESSAGE_STATE)"
	if !strings.Contains(text, want) {
		t.Fatalf("no short failure line:\n%s", text)
	}
	for _, bad := range []string{"<", "base64", "iVBOR", "Server time", "ran to its end", "system program", "finished"} {
		if strings.Contains(text, bad) {
			t.Fatalf("answer carries %q:\n%s", bad, text)
		}
	}
	if len(text) > 600 {
		t.Fatalf("answer is %d characters:\n%s", len(text), text)
	}
	if !strings.Contains(text, "The breakpoint this RUN set is removed again.") {
		t.Fatalf("no word of the breakpoint:\n%s", text)
	}
	if got := f.lastPost(); len(got) != 0 {
		t.Fatalf("the RUN's breakpoint is still registered: %v", got)
	}

	// The same RUN again sets its breakpoint afresh.
	res, _ = s.handleDebuggerRun(context.Background(), runRequest(args))
	if text := resultText(res); res.IsError || strings.Contains(text, "already") || !strings.Contains(text, "Breakpoint set at ZDEMO line 10.") {
		t.Fatalf("second RUN: %s", text)
	}
}

// A breakpoint set before RUN, by SET_BREAKPOINT, is used and kept; one RUN
// added beside it is the only one taken down.
func TestDebugRunKeepsBreakpointsItDidNotSet(t *testing.T) {
	s, f := debugRunFailServer(t, http.StatusOK, "Hello")
	ctx := context.Background()
	if res, _ := s.handleSetBreakpoint(ctx, runRequest(map[string]any{"program": "ZDEMO", "line": float64(10)})); res.IsError {
		t.Fatal(resultText(res))
	}

	// RUN at the very same line: SAP refuses a second one as "already existing".
	res, _ := s.handleDebuggerRun(ctx, runRequest(map[string]any{"report": "ZDEMO", "program": "ZDEMO", "line": float64(10), "timeout": float64(5)}))
	text := resultText(res)
	if res.IsError {
		t.Fatalf("RUN at an existing breakpoint failed: %s", text)
	}
	for _, want := range []string{
		"Breakpoint at ZDEMO line 10 was already set; RUN uses it.",
		"The program finished without reaching the breakpoint. Output:\nHello",
		"If ZDEMO is a system program (TRDIR status S), the debugger does not stop in it.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "removed") {
		t.Fatalf("a breakpoint RUN did not set was taken down:\n%s", text)
	}
	if got := f.lastPost(); len(got) != 1 || !strings.Contains(got[0], "#start=10") {
		t.Fatalf("the earlier breakpoint is gone: %v", got)
	}

	// RUN at another line: its own breakpoint goes, the earlier one stays.
	res, _ = s.handleDebuggerRun(ctx, runRequest(map[string]any{"report": "ZDEMO", "program": "ZDEMO", "line": float64(20), "timeout": float64(5)}))
	if text := resultText(res); res.IsError || !strings.Contains(text, "The breakpoint this RUN set is removed again.") {
		t.Fatalf("RUN at line 20: %s", text)
	}
	if got := f.lastPost(); len(got) != 1 || !strings.Contains(got[0], "#start=10") {
		t.Fatalf("after the RUN, the set is %v; want the line 10 breakpoint only", got)
	}
}

func TestRunErrorTextCompactsSAPAnswers(t *testing.T) {
	page := &adt.APIError{StatusCode: 500, Path: "/sap/bc/adt/programs/programrun/zsf_demo", Message: sapErrorPage}
	if got, want := runErrorText(page), "500 SAP Internal Server Error ERROR: Define an output device in your user master data (SSFCOMPOSER 010) (termination: ERROR_MESSAGE_STATE)"; got != want {
		t.Fatalf("HTML page:\ngot  %q\nwant %q", got, want)
	}
	// A page that does not say its status gets it named.
	bare := &adt.APIError{StatusCode: 500, Path: "/x", Message: "<html><body><p>Define an output device</p></body></html>"}
	if got := runErrorText(fmt.Errorf("running: %w", bare)); got != "HTTP 500: Define an output device" {
		t.Fatalf("bare page: %q", got)
	}
	// Only a title: the title.
	if got := runErrorText(errors.New("<html><head><title>Logon failed</title></head><body></body></html>")); got != "Logon failed" {
		t.Fatalf("title only: %q", got)
	}
	// An ADT exception document is shortened as the debugger shortens it.
	xmlErr := errors.New(`detach: ADT 500: <?xml version="1.0" encoding="utf-8"?><exc:exception xmlns:exc="http://www.sap.com/abapxml/types/communicationframework"><type id="ExceptionResourceFailure"/><message lang="EN">Program ZDEMO ended</message></exc:exception>`)
	if got := runErrorText(xmlErr); strings.Contains(got, "<") || !strings.Contains(got, "Program ZDEMO ended") {
		t.Fatalf("XML: %q", got)
	}
	// Plain errors pass as they are.
	if got := runErrorText(errors.New("boom")); got != "boom" {
		t.Fatalf("plain: %q", got)
	}
	// Long text is capped.
	long := "<html><body><p>" + strings.Repeat("Ä word ", 200) + "</p></body></html>"
	if got := runErrorText(errors.New(long)); len(got) > runErrorMaxChars+len("…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("long: %d characters: %q", len(got), got)
	}
}

// DETACH and RUN_RESULT report a failed run the same short way.
func TestRunOutcomeReportsCompactErrors(t *testing.T) {
	o := debugRunOutcome{err: &adt.APIError{StatusCode: 500, Path: "/x", Message: sapErrorPage}}
	want := "it failed: 500 SAP Internal Server Error ERROR: Define an output device in your user master data (SSFCOMPOSER 010) (termination: ERROR_MESSAGE_STATE)"
	if got := o.head(detachOutputMaxLines); got != want {
		t.Fatalf("DETACH:\ngot  %q\nwant %q", got, want)
	}
	if got := o.text(runResultMaxChars); got != want {
		t.Fatalf("RUN_RESULT:\ngot  %q\nwant %q", got, want)
	}
}

// WRITE in RUN's abap code fails, and the answer says why and what to do.
func TestRunOutcomeExplainsListOutput(t *testing.T) {
	o := debugRunOutcome{err: errors.New("The code did not finish: Use of ABAP List features is not allowed in this context")}
	for _, got := range []string{o.head(detachOutputMaxLines), o.text(runResultMaxChars), o.noStopText("", false)} {
		for _, want := range []string{"Use of ABAP List features", "inside an ABAP Unit test method", "lv_result", "return_value( … )", "RUN it with report="} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q:\n%s", want, got)
			}
		}
	}
	if got := (debugRunOutcome{err: errors.New("boom")}).text(100); strings.Contains(got, "ABAP Unit") {
		t.Fatalf("hint on another failure: %s", got)
	}
}

func TestNoStopTextTellsFailedFromFinished(t *testing.T) {
	failed := debugRunOutcome{err: errors.New("SSF_OPEN failed")}.noStopText("ZDEMO", true)
	if failed != "The program failed before reaching the breakpoint: SSF_OPEN failed" {
		t.Fatalf("failed: %q", failed)
	}
	finished := debugRunOutcome{}.noStopText("ZDEMO", false)
	if finished != "The program finished without reaching a breakpoint, with no output.\nIf ZDEMO is a system program (TRDIR status S), the debugger does not stop in it." {
		t.Fatalf("finished: %q", finished)
	}
}
