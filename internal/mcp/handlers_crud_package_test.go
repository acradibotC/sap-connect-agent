package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

// Both ways to create a package put the software component and the transport
// layer on the wire. CreatePackage dropped the layer, CreateObject dropped
// both, and SAP refused the package (TR427, TR459) naming an empty value.
func TestCreatePackageSendsComponentAndLayer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		call   func(*Server) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
		params map[string]any
	}{
		{"CreatePackage", func(s *Server) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.handleCreatePackage
		}, map[string]any{"name": "zdemo_sub", "parent": "zdemo"}},
		{"CreateObject", func(s *Server) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.handleCreateObject
		}, map[string]any{"object_type": "DEVC/K", "name": "ZDEMO_SUB", "package_name": "ZDEMO"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var body, corrNr string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-CSRF-Token", "TOKEN")
				if r.Method == http.MethodPost && r.URL.Path == "/sap/bc/adt/packages" {
					b, _ := io.ReadAll(r.Body)
					mu.Lock()
					body, corrNr = string(b), r.URL.Query().Get("corrNr")
					mu.Unlock()
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer ts.Close()
			server := NewServer(&Config{
				BaseURL: ts.URL, Username: "u", Password: "p", Client: "001", Language: "EN",
				AllowedPackages: []string{"ZDEMO*"}, EnableTransports: true, AllowTransportableEdits: true,
			})
			params := map[string]any{
				"description": "Demo", "transport": "A4HK900001",
				"software_component": "home", "transport_layer": "zdev",
			}
			for k, v := range tc.params {
				params[k] = v
			}
			res, err := tc.call(server)(context.Background(), newRequest(params))
			if err != nil {
				t.Fatal(err)
			}
			if res.IsError {
				t.Fatalf("refused: %+v", res.Content)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, want := range []string{
				`<pack:softwareComponent pack:name="HOME"/>`, `<pack:transportLayer pack:name="ZDEV"/>`,
				`<pack:superPackage adtcore:name="ZDEMO"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %s:\n%s", want, body)
				}
			}
			if corrNr != "A4HK900001" {
				t.Errorf("corrNr = %q", corrNr)
			}
		})
	}
}
