package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

// A fake ADT: the listener answers "nobody stopped" once the program has run,
// and the program run answers its list output.
func debugRunServer(t *testing.T) (*Server, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	ran := make(chan struct{})
	var runs, listens atomic.Int32
	sap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-CSRF-Token", "token-1234567890")
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sap/bc/adt/debugger/listeners"):
			listens.Add(1)
			select {
			case <-ran:
			case <-time.After(5 * time.Second):
			}
			w.WriteHeader(http.StatusOK) // empty body: the listener timed out
		case r.Method == http.MethodPost && r.URL.Path == "/sap/bc/adt/programs/programrun/zdemo_report":
			if runs.Add(1) == 1 {
				close(ran)
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("Hello from ZDEMO_REPORT"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(sap.Close)
	s := NewServer(&Config{BaseURL: sap.URL, Client: "001", Username: "TESTUSER", Password: "secret"})
	old := debugRunLead
	debugRunLead = 50 * time.Millisecond
	t.Cleanup(func() { debugRunLead = old })
	return s, &runs, &listens
}

func runRequest(args map[string]any) mcp.CallToolRequest {
	var req mcp.CallToolRequest
	req.Params.Arguments = args
	return req
}

func TestDebugRunStartsTheReportWhileListening(t *testing.T) {
	s, runs, listens := debugRunServer(t)
	res, err := s.handleDebuggerRun(context.Background(), runRequest(map[string]any{"report": "ZDEMO_REPORT", "timeout": float64(5)}))
	if err != nil {
		t.Fatal(err)
	}
	text := resultText(res)
	if res.IsError {
		t.Fatalf("error: %s", text)
	}
	if listens.Load() != 1 || runs.Load() != 1 {
		t.Fatalf("listens %d, runs %d", listens.Load(), runs.Load())
	}
	if !(strings.Contains(text, "without reaching a breakpoint") || strings.Contains(text, "without stopping")) || !strings.Contains(text, "Hello from ZDEMO_REPORT") {
		t.Fatalf("got: %s", text)
	}
	// The one cause nothing else in the answer would show.
	if !strings.Contains(text, "If ZDEMO_REPORT is a system program (TRDIR status S), the debugger does not stop in it.") {
		t.Fatalf("no system-program hint: %s", text)
	}
}

func TestDebugRunNeedsExactlyOneThingToRun(t *testing.T) {
	s, runs, _ := debugRunServer(t)
	for _, args := range []map[string]any{{}, {"report": "ZDEMO_REPORT", "abap": "WRITE 1."}} {
		res, _ := s.handleDebuggerRun(context.Background(), runRequest(args))
		if !res.IsError || !strings.Contains(resultText(res), "report") {
			t.Fatalf("%v: got %s", args, resultText(res))
		}
	}
	if runs.Load() != 0 {
		t.Fatal("a refused RUN ran something")
	}
}

func TestDebugRunIsRefusedReadOnly(t *testing.T) {
	var hits atomic.Int32
	sap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer sap.Close()
	s := NewServer(&Config{BaseURL: sap.URL, Client: "001", Username: "TESTUSER", Password: "secret", ReadOnly: true})
	res, _ := s.handleDebuggerRun(context.Background(), runRequest(map[string]any{"report": "ZDEMO_REPORT"}))
	if !res.IsError || hits.Load() != 0 {
		t.Fatalf("read-only RUN: error=%v, requests=%d: %s", res.IsError, hits.Load(), resultText(res))
	}
}

// How the last run ended stays readable after DETACH gave up waiting.
func TestDebugRunResultKeepsTheLastOutcome(t *testing.T) {
	s, _, _ := debugRunServer(t)
	if res, _ := s.handleDebuggerRun(context.Background(), runRequest(map[string]any{"report": "ZDEMO_REPORT", "timeout": float64(5)})); res.IsError {
		t.Fatal(resultText(res))
	}
	res, _ := s.handleDebuggerRunResult(context.Background(), runRequest(nil))
	if text := resultText(res); !strings.Contains(text, "report ZDEMO_REPORT") || !strings.Contains(text, "Hello from ZDEMO_REPORT") {
		t.Fatalf("got: %s", text)
	}
}
