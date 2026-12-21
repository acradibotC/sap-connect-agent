package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// rangeInclSource is a 12-line include as ADT serves it (CRLF). It names a
// class, so a read with dependency context would ask SAP for ZCL_DEP.
func rangeInclSource() string {
	var b strings.Builder
	for i := 1; i <= 12; i++ {
		if i == 5 {
			b.WriteString("DATA lo TYPE REF TO zcl_dep.\r\n")
			continue
		}
		fmt.Fprintf(&b, "* line %d\r\n", i)
	}
	return b.String()
}

// includeSAP serves /1BCDWB/LSF00000417F01 as an include only: the program
// URL answers 404, as ADT does for an include. It records every request.
func includeSAP(t *testing.T) (*Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.ToLower(r.URL.Path)
		mu.Lock()
		seen = append(seen, r.Method+" "+p)
		mu.Unlock()
		w.Header().Set("X-CSRF-Token", "t")
		if r.Method == http.MethodGet && p == "/sap/bc/adt/programs/includes//1bcdwb/lsf00000417f01/source/main" {
			_, _ = w.Write([]byte(rangeInclSource()))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(ts.Close)
	s := NewServer(&Config{BaseURL: ts.URL, Username: "u", Password: "p", Client: "001", Language: "EN", Mode: "hyperfocused"})
	return s, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

func callSAP(t *testing.T, s *Server, action, target string, params map[string]any) (string, bool) {
	t.Helper()
	res, err := s.handleUniversalTool(context.Background(), newRequest(map[string]any{
		"action": action, "target": target, "params": params,
	}))
	if err != nil {
		t.Fatal(err)
	}
	return resultText(res), res.IsError
}

func TestReadLineRange(t *testing.T) {
	const want = "* lines 4–6 of 12\n4  * line 4\n5  DATA lo TYPE REF TO zcl_dep.\n6  * line 6\n"
	for _, tc := range []struct {
		name   string
		target string
		params map[string]any
	}{
		{"start/end as numbers, PROG naming an include", "PROG /1BCDWB/LSF00000417F01", map[string]any{"start_line": float64(4), "end_line": float64(6)}},
		{"start/end as strings", "PROG /1BCDWB/LSF00000417F01", map[string]any{"start_line": "4", "end_line": "6"}},
		{"offset/limit, INCL", "INCL /1BCDWB/LSF00000417F01", map[string]any{"offset": float64(4), "limit": float64(3)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, seen := includeSAP(t)
			text, isErr := callSAP(t, s, "read", tc.target, tc.params)
			if isErr || text != want {
				t.Fatalf("got (err=%v)\n%q\nwant\n%q", isErr, text, want)
			}
			// No dependency context: nothing is asked about ZCL_DEP.
			for _, r := range seen() {
				if strings.Contains(r, "zcl_dep") {
					t.Fatalf("a range read fetched dependency context: %v", seen())
				}
			}
		})
	}
}

func TestReadLineRangeClampsAndPads(t *testing.T) {
	s, _ := includeSAP(t)
	text, isErr := callSAP(t, s, "read", "INCL /1BCDWB/LSF00000417F01", map[string]any{"start_line": float64(9), "end_line": float64(500)})
	want := "* lines 9–12 of 12\n 9  * line 9\n10  * line 10\n11  * line 11\n12  * line 12\n"
	if isErr || text != want {
		t.Fatalf("got %q, want %q", text, want)
	}
	text, _ = callSAP(t, s, "read", "INCL /1BCDWB/LSF00000417F01", map[string]any{"start_line": float64(13)})
	if !strings.Contains(text, "past the end: the source has 12 lines") {
		t.Fatalf("got %q", text)
	}
}

func TestReadLineRangeRefusesBadRangeBeforeAnyRequest(t *testing.T) {
	for _, params := range []map[string]any{
		{"start_line": float64(0)},
		{"start_line": float64(10), "end_line": float64(5)},
		{"start_line": "x"},
		{"limit": float64(0)},
	} {
		s, seen := includeSAP(t)
		text, isErr := callSAP(t, s, "read", "INCL /1BCDWB/LSF00000417F01", params)
		if !isErr {
			t.Fatalf("%v: want an error, got %q", params, text)
		}
		if len(seen()) != 0 {
			t.Fatalf("%v: a bad range reached SAP: %v", params, seen())
		}
	}
}

func TestReadWithoutRangeIsUnchanged(t *testing.T) {
	s, _ := includeSAP(t)
	text, isErr := callSAP(t, s, "read", "INCL /1BCDWB/LSF00000417F01", map[string]any{"include_context": false})
	if isErr || text != rangeInclSource() {
		t.Fatalf("got %q", text)
	}
}

type grepOut struct {
	ObjectURL string `json:"objectUrl"`
	Matches   []struct {
		LineNumber    int      `json:"lineNumber"`
		MatchedLine   string   `json:"matchedLine"`
		ContextBefore []string `json:"contextBefore"`
	} `json:"matches"`
	Message string `json:"message"`
}

func TestGrepIncludeByProgOrIncl(t *testing.T) {
	for _, target := range []string{"PROG /1BCDWB/LSF00000417F01", "INCL /1BCDWB/LSF00000417F01"} {
		t.Run(target, func(t *testing.T) {
			s, _ := includeSAP(t)
			text, isErr := callSAP(t, s, "grep", target, map[string]any{"pattern": "zcl_dep", "context_lines": float64(1)})
			if isErr {
				t.Fatalf("grep failed: %s", text)
			}
			var got grepOut
			if err := json.Unmarshal([]byte(text), &got); err != nil {
				t.Fatalf("not JSON: %v\n%s", err, text)
			}
			if len(got.Matches) != 1 || got.Matches[0].LineNumber != 5 {
				t.Fatalf("matches: %s", text)
			}
			m := got.Matches[0]
			if m.MatchedLine != "DATA lo TYPE REF TO zcl_dep." {
				t.Fatalf("matchedLine = %q (a trailing CR?)", m.MatchedLine)
			}
			if len(m.ContextBefore) != 1 || m.ContextBefore[0] != "* line 4" {
				t.Fatalf("contextBefore = %q", m.ContextBefore)
			}
			if !strings.Contains(got.ObjectURL, "/programs/includes/") {
				t.Fatalf("objectUrl = %q, want the include URL", got.ObjectURL)
			}
		})
	}
}
