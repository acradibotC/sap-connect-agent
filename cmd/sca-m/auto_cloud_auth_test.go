package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/acradibotC/sap-connect-agent/internal/mcp"
	"github.com/spf13/cobra"
)

func TestAutoCloudPasswordAuth(t *testing.T) {
	samlGateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://accounts.sap.com/saml2/idp/sso", http.StatusFound)
	}))
	defer samlGateSrv.Close()

	basicGateSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="SAP"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer basicGateSrv.Close()

	for _, tc := range []struct {
		name, url, user string
		explicit, cloud bool
	}{
		{"BTP", "https://tenant.abap-web.jp20.hana.ondemand.com", "test", false, true},
		{"S4 public", "https://tenant.s4hana.cloud.sap", "test", false, true},
		{"email user on custom domain", "https://sap.example.org", "developer@example.com", false, true},
		{"probed SAML redirect server", samlGateSrv.URL, "TESTUSER", false, true},
		{"probed Basic auth server", basicGateSrv.URL, "TESTUSER", false, false},
		{"on prem", "https://sap.example.org", "TESTUSER", false, false},
		{"explicit cookie", "https://tenant.s4hana.cloud.sap", "developer@example.com", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := cfg
			defer func() { cfg = old }()
			cfg = &mcp.Config{BaseURL: tc.url, Username: tc.user, Password: "test"}
			cmd := &cobra.Command{}
			f := cmd.Flags()
			f.Bool("sso", false, "")
			f.Bool("browser-auth", false, "")
			f.Bool("saml-auth", false, "")
			f.String("saml-user", "", "")
			f.String("saml-password", "", "")
			f.String("cookie-file", "", "")
			f.String("cookie-string", "", "")
			f.String("credential-cmd", "", "")
			f.String("auth", "auto", "")
			f.String("system-kind", "auto", "")
			if tc.explicit {
				_ = f.Set("cookie-file", "example")
			}
			if err := autoCloudPasswordAuth(cmd); err != nil {
				t.Fatal(err)
			}
			useSAML, _ := f.GetBool("saml-auth")
			if useSAML != tc.cloud {
				t.Fatalf("SAML=%v want %v", useSAML, tc.cloud)
			}
			if tc.cloud && (cfg.Username != "" || cfg.Password != "") {
				t.Fatal("Basic auth was not cleared")
			}
			if !tc.cloud && cfg.Username == "" {
				t.Fatal("original auth changed")
			}
		})
	}
}
