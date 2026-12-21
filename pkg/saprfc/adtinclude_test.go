package saprfc

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// fakeADT answers by path prefix and keeps what it was sent.
type fakeADT struct {
	mu      sync.Mutex
	answers map[string]string // path prefix → XML body (200)
	sent    []ADTRequest
}

func (f *fakeADT) Do(_ context.Context, req ADTRequest) (*ADTResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, req)
	path := req.URI
	if i := strings.Index(path, "?"); i >= 0 {
		path = path[:i]
	}
	best := ""
	for prefix := range f.answers {
		if strings.HasPrefix(path, prefix) && len(prefix) > len(best) {
			best = prefix
		}
	}
	if best == "" {
		return &ADTResponse{Status: 404, Body: []byte("not found")}, nil
	}
	return &ADTResponse{Status: 200, Body: []byte(f.answers[best])}, nil
}

func (f *fakeADT) last(method, prefix string) *ADTRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.sent) - 1; i >= 0; i-- {
		if f.sent[i].Method == method && strings.HasPrefix(f.sent[i].URI, prefix) {
			return &f.sent[i]
		}
	}
	return nil
}

const searchInclude = `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/includes/zdemo_f01" adtcore:type="PROG/I" adtcore:name="ZDEMO_F01"/>
</adtcore:objectReferences>`

const searchProgram = `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/programs/zdemo" adtcore:type="PROG/P" adtcore:name="ZDEMO"/>
</adtcore:objectReferences>`

const oneMain = `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/programs/zdemo" adtcore:type="PROG/P" adtcore:name="ZDEMO"/>
</adtcore:objectReferences>`

const twoMains = `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/programs/zdemo" adtcore:type="PROG/P" adtcore:name="ZDEMO"/>
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/programs/zdemo2" adtcore:type="PROG/P" adtcore:name="ZDEMO2"/>
</adtcore:objectReferences>`

// A line in an include is placed with the program it runs in, as Eclipse does;
// without it SAP refuses the breakpoint.
func TestIncludeLineCarriesItsMainProgram(t *testing.T) {
	f := &fakeADT{answers: map[string]string{
		"/sap/bc/adt/repository/informationsystem/search":        searchInclude,
		"/sap/bc/adt/programs/includes/zdemo_f01/mainprograms": oneMain,
	}}
	d := NewADTDebugger(f, "TESTUSER")
	uri, err := d.ResolveLineURI(context.Background(), "ZDEMO_F01", "")
	if err != nil {
		t.Fatal(err)
	}
	want := "/sap/bc/adt/programs/includes/zdemo_f01/source/main?context=" + url.QueryEscape("/sap/bc/adt/programs/programs/zdemo")
	if uri != want {
		t.Fatalf("got %s\nwant %s", uri, want)
	}
}

func TestIncludeOfSeveralProgramsNeedsMainProgram(t *testing.T) {
	f := &fakeADT{answers: map[string]string{
		"/sap/bc/adt/repository/informationsystem/search":        searchInclude,
		"/sap/bc/adt/programs/includes/zdemo_f01/mainprograms": twoMains,
	}}
	d := NewADTDebugger(f, "TESTUSER")
	_, err := d.ResolveLineURI(context.Background(), "ZDEMO_F01", "")
	if err == nil || !strings.Contains(err.Error(), "main_program") || !strings.Contains(err.Error(), "ZDEMO2") {
		t.Fatalf("want a request for main_program naming both programs, got %v", err)
	}
}

func TestNamedMainProgramIsUsedAsGiven(t *testing.T) {
	// one search document holding both names serves both lookups
	f := &fakeADT{answers: map[string]string{"/sap/bc/adt/repository/informationsystem/search": `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/includes/zdemo_f01" adtcore:type="PROG/I" adtcore:name="ZDEMO_F01"/>
<adtcore:objectReference adtcore:uri="/sap/bc/adt/programs/programs/zdemo" adtcore:type="PROG/P" adtcore:name="ZDEMO"/>
</adtcore:objectReferences>`}}
	d := NewADTDebugger(f, "TESTUSER")
	got, err := d.ResolveLineURI(context.Background(), "ZDEMO_F01", "zdemo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got, "?context="+url.QueryEscape("/sap/bc/adt/programs/programs/zdemo")) {
		t.Fatalf("got %s", got)
	}
	if f.last("GET", "/sap/bc/adt/programs/includes/zdemo_f01/mainprograms") != nil {
		t.Fatal("a named main program must not be looked up")
	}
}

func TestProgramLineHasNoContext(t *testing.T) {
	f := &fakeADT{answers: map[string]string{"/sap/bc/adt/repository/informationsystem/search": searchProgram}}
	d := NewADTDebugger(f, "TESTUSER")
	uri, err := d.ResolveLineURI(context.Background(), "ZDEMO", "")
	if err != nil {
		t.Fatal(err)
	}
	if uri != "/sap/bc/adt/programs/programs/zdemo/source/main" {
		t.Fatalf("got %s", uri)
	}
}

// Run-to-line sends the place it runs to; a plain step sends none.
func TestStepToSendsItsTarget(t *testing.T) {
	f := &fakeADT{answers: map[string]string{"/sap/bc/adt/debugger": "<ok/>"}}
	d := NewADTDebugger(f, "TESTUSER")
	target := "/sap/bc/adt/programs/includes/zdemo_f01/source/main?context=x#start=76"
	if _, err := d.ADTStepTo(context.Background(), "stepRunToLine", target); err != nil {
		t.Fatal(err)
	}
	req := f.last("POST", "/sap/bc/adt/debugger?")
	q, _ := url.ParseQuery(req.URI[strings.Index(req.URI, "?")+1:])
	if q.Get("method") != "stepRunToLine" || q.Get("uri") != target {
		t.Fatalf("got %s", req.URI)
	}
	if _, err := d.ADTStep(context.Background(), "stepOver"); err != nil {
		t.Fatal(err)
	}
	if req := f.last("POST", "/sap/bc/adt/debugger?"); strings.Contains(req.URI, "uri=") {
		t.Fatalf("a plain step named a place: %s", req.URI)
	}
}

// After terminateDebuggee SAP answers 500 "session ended": that is the success.
func TestDebuggeeEndedReadsTheSessionEnd(t *testing.T) {
	ended := &ADTResponse{Status: 500, Body: []byte(`<exc:exception xmlns:exc="http://www.sap.com/abapxml/types/communicationframework"><message lang="EN">An exception was raised</message><properties><entry key="previous2ExceptionClassName">CX_TPDA_SYS_COMM_DBGSESSIONEND</entry><entry key="com.sap.adt.communicationFramework.subType">terminateDebuggee</entry></properties></exc:exception>`)}
	if err := adtError("terminateDebuggee", ended); !DebuggeeEnded(err) {
		t.Fatalf("a session end must read as ended: %v", err)
	}
	other := &ADTResponse{Status: 500, Body: []byte(`<exc:exception><message lang="EN">No authorization</message></exc:exception>`)}
	if DebuggeeEnded(adtError("stepOver", other)) || DebuggeeEnded(nil) {
		t.Fatal("another failure is no session end")
	}
}

// A URI is kept as given: upper-cased, an escaped namespace no longer maps.
func TestGivenURIIsKeptAsIs(t *testing.T) {
	d := NewADTDebugger(&fakeADT{answers: map[string]string{}}, "TESTUSER")
	in := "/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000001f01"
	got, err := d.ResolveSourceURI(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if got != in+"/source/main" {
		t.Fatalf("got %s", got)
	}
}

// Generated code is not in the search index; it is found where ADT serves it.
func TestGeneratedIncludeIsFoundWithoutTheIndex(t *testing.T) {
	f := &fakeADT{answers: map[string]string{
		"/sap/bc/adt/repository/informationsystem/search":               `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core"/>`,
		"/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000001f01":     "<include/>",
	}}
	d := NewADTDebugger(f, "TESTUSER")
	got, err := d.ResolveSourceURI(context.Background(), "/1BCDWB/LSF00000001F01")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000001f01/source/main" {
		t.Fatalf("got %s", got)
	}
}

// While a program is stopped, a changed set reaches it too: the stored set
// (scope external) and then the program's own copy (scope debugger, full
// sync). Before any attach only the stored set is sent; a detach clears the
// program's copy first, so it does not stop again for a debugger that left.
func TestBreakpointSetIsSyncedToAnAttachedDebuggee(t *testing.T) {
	f := &fakeADT{answers: map[string]string{
		"/sap/bc/adt/debugger/breakpoints": `<dbg:breakpoints xmlns:dbg="http://www.sap.com/adt/debugger"/>`,
		"/sap/bc/adt/debugger":             "<ok/>",
	}}
	d := NewADTDebugger(f, "TESTUSER")
	bodies := func() []string {
		var out []string
		for _, r := range f.sent {
			if r.Method == "POST" && strings.HasPrefix(r.URI, "/sap/bc/adt/debugger/breakpoints") {
				out = append(out, string(r.Body))
			}
		}
		return out
	}
	if _, err := d.ADTSetBreakpoints(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if b := bodies(); len(b) != 1 || !strings.Contains(b[0], `scope="external"`) || strings.Contains(b[0], "syncScope") {
		t.Fatalf("before attach: %q", b)
	}
	if _, err := d.ADTAttach(context.Background(), "DBG1", "TESTUSER"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ADTSetBreakpoints(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	b := bodies()
	if len(b) != 3 || !strings.Contains(b[1], `scope="external"`) ||
		!strings.Contains(b[2], `scope="debugger"`) || !strings.Contains(b[2], `<syncScope mode="full">`) {
		t.Fatalf("while attached: %q", b[1:])
	}
	_ = d.DetachDebuggee(context.Background())
	b = bodies()
	if len(b) != 4 || !strings.Contains(b[3], `scope="debugger"`) {
		t.Fatalf("detach did not clear the program breakpoints first: %q", b[3:])
	}
}
