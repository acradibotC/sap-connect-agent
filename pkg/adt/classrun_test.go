package adt

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// classrunServer is a fake ADT that serves one class's source and answers
// classrun with a console text, counting the classrun calls.
type classrunServer struct {
	mu       sync.Mutex
	source   string
	runs     int
	requests []string
}

func (f *classrunServer) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	w.Header().Set("x-csrf-token", "tok")
	switch {
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sap/bc/adt/oo/classrun/"):
		f.runs++
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("Loaded 3 rows\n"))
	case strings.HasSuffix(r.URL.Path, "/source/main"):
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(f.source))
	case strings.Contains(r.URL.Path, "/repository/informationsystem/search"):
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><adtcore:objectReferences xmlns:adtcore="http://www.sap.com/adt/core"/>`))
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func newClassrunServer(t *testing.T, source string) (*classrunServer, *httptest.Server) {
	t.Helper()
	f := &classrunServer{source: source}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return f, srv
}

const classrunSource = "CLASS zcl_demo_load DEFINITION PUBLIC FINAL CREATE PUBLIC.\n  PUBLIC SECTION.\n    INTERFACES if_oo_adt_classrun.\nENDCLASS.\n"

func TestRunClassAnswersTheConsole(t *testing.T) {
	f, srv := newClassrunServer(t, classrunSource)
	c := NewClient(srv.URL, "u", "p")
	out, err := c.RunClass(t.Context(), "zcl_demo_load")
	if err != nil {
		t.Fatal(err)
	}
	if out != "Loaded 3 rows\n" || f.runs != 1 {
		t.Fatalf("output %q, runs %d", out, f.runs)
	}
	last := f.requests[len(f.requests)-1]
	if last != "POST /sap/bc/adt/oo/classrun/ZCL_DEMO_LOAD" {
		t.Fatalf("last request %q", last)
	}
}

func TestRunClassRefusesBeforeRunning(t *testing.T) {
	cases := []struct {
		name, class, source string
		opts                []Option
		want                string
	}{
		{"read only", "ZCL_DEMO_LOAD", classrunSource, []Option{WithSafety(SafetyConfig{ReadOnly: true})}, ""},
		{"not a name", "ZCL_X'; DELETE", classrunSource, nil, "not a class name"},
		{"no classrun interface", "ZCL_DEMO_LOAD", "CLASS zcl_demo_load DEFINITION PUBLIC.\nENDCLASS.\n", nil, "IF_OO_ADT_CLASSRUN"},
		{"package not allowed", "ZCL_DEMO_LOAD", classrunSource, []Option{WithSafety(SafetyConfig{AllowedPackages: []string{"ZDEMO"}})}, "package"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, srv := newClassrunServer(t, tc.source)
			c := NewClient(srv.URL, "u", "p", tc.opts...)
			_, err := c.RunClass(t.Context(), tc.class)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want a refusal containing %q, got %v", tc.want, err)
			}
			if f.runs != 0 {
				t.Fatal("the class ran although it was refused")
			}
			if tc.name == "read only" && len(f.requests) != 0 {
				t.Fatalf("read-only sent %v", f.requests)
			}
		})
	}
}

func TestRunClassAcceptsAnInheritedInterface(t *testing.T) {
	f, srv := newClassrunServer(t, "CLASS zcl_demo_child DEFINITION PUBLIC INHERITING FROM zcl_demo_base.\nENDCLASS.\n")
	c := NewClient(srv.URL, "u", "p")
	if _, err := c.RunClass(t.Context(), "ZCL_DEMO_CHILD"); err != nil || f.runs != 1 {
		t.Fatalf("err %v, runs %d", err, f.runs)
	}
}
