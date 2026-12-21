package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/saprfc"
)

// With a password manager as the logon source (--keepassxc), the debug
// session's own connection logs on with the same logon, and the manager is
// asked once for both. It used to send nothing: SAP answered 401 "No logon
// data provided" and setting a breakpoint failed.
func TestDebugSessionUsesTheServersCredentialSource(t *testing.T) {
	var unauthenticated atomic.Int32
	sap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "TESTUSER" || p != "pw" {
			unauthenticated.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-CSRF-Token", "token-1234567890")
		w.WriteHeader(http.StatusOK)
	}))
	defer sap.Close()

	var asked atomic.Int32
	s := NewServer(&Config{
		BaseURL:  sap.URL,
		Client:   "001",
		Username: "TESTUSER",
		CredentialSource: func(context.Context) (string, string, error) {
			asked.Add(1)
			return "TESTUSER", "pw", nil
		},
	})
	if _, err := s.adtClient.SearchObject(context.Background(), "ZCL_*", 1); err != nil {
		t.Logf("server client search: %v", err) // the fake answers no XML; the logon is what counts
	}
	transport, err := s.statefulADTTransport()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := transport.Do(context.Background(), saprfc.ADTRequest{Method: "GET", URI: "/sap/bc/adt/debugger/listeners"}); err != nil && adt.IsIdentityMismatch(err) {
		t.Fatal(err)
	}
	if n := unauthenticated.Load(); n != 0 {
		t.Errorf("%d requests reached SAP without a logon", n)
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("the password manager was asked %d times, want 1", n)
	}
}
