package saprfc

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

// A Smart Form's generated include lives in a namespaced function group, and
// the program it runs in is that group's pool, /NS/SAPL<group>. Neither the
// search nor ADT's program resource knows the pool; the group stands for it.
func TestFunctionPoolMainProgramIsItsGroup(t *testing.T) {
	f := &fakeADT{answers: map[string]string{
		"/sap/bc/adt/repository/informationsystem/search": emptySearch,
		// the include is served, though the search does not return it
		"/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000417f01": "<source/>",
	}}
	d := NewADTDebugger(f, "TESTUSER")
	got, err := d.ResolveLineURI(context.Background(), "/1BCDWB/LSF00000417F01", "/1BCDWB/SAPLSF00000417")
	if err != nil {
		t.Fatal(err)
	}
	want := "/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000417f01/source/main?context=" +
		url.QueryEscape("/sap/bc/adt/functions/groups/%2f1bcdwb%2fsf00000417")
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, req := range f.sent {
		if strings.Contains(strings.ToLower(req.URI), "saplsf00000417") {
			t.Fatalf("the pool was looked up as a program: %s %s", req.Method, req.URI)
		}
	}
	if f.last("GET", "/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000417f01/mainprograms") != nil {
		t.Fatal("a named main program must not be looked up")
	}
}

const emptySearch = `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core"/>`

func TestFunctionPoolGroup(t *testing.T) {
	for in, want := range map[string]string{
		"SAPLZDEMO_FG":           "ZDEMO_FG",
		"saplzdemo_fg":           "ZDEMO_FG",
		"/1BCDWB/SAPLSF00000417": "/1BCDWB/SF00000417",
		" /NS/SAPLGROUP ":        "/NS/GROUP",
	} {
		if got, ok := functionPoolGroup(in); !ok || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "ZDEMO", "SAPL", "/NS/SAPL", "/1BCDWB/SF00000417", "SAPMSSY0", "/NS/", "/sap/bc/adt/programs/programs/saplzfoo"} {
		if got, ok := functionPoolGroup(in); ok {
			t.Errorf("%q: not a function pool, got %q", in, got)
		}
	}
}

// Leaving main_program out still asks ADT which programs use the include.
func TestFunctionGroupIncludeWithoutMainProgramAsksADT(t *testing.T) {
	f := &fakeADT{answers: map[string]string{
		"/sap/bc/adt/repository/informationsystem/search":          emptySearch,
		"/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000417f01": "<source/>",
		"/sap/bc/adt/programs/includes/%2f1bcdwb%2flsf00000417f01/mainprograms": `<adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core">
<adtcore:objectReference adtcore:uri="/sap/bc/adt/functions/groups/%2f1bcdwb%2fsf00000417" adtcore:type="FUGR/F" adtcore:name="/1BCDWB/SF00000417"/>
</adtcore:objectReferences>`,
	}}
	d := NewADTDebugger(f, "TESTUSER")
	got, err := d.ResolveLineURI(context.Background(), "/1BCDWB/LSF00000417F01", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got, "?context="+url.QueryEscape("/sap/bc/adt/functions/groups/%2f1bcdwb%2fsf00000417")) {
		t.Fatalf("got %s", got)
	}
}
