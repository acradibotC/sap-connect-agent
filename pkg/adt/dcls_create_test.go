package adt

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The DCL collection takes one content type and its own root element; the
// name of the POSTed object and the later requests must agree with it.
func TestDeployFromFileCreatesAnAccessControl(t *testing.T) {
	const object = "/sap/bc/adt/acm/dcl/sources/zi_demo"
	const source = "define role ZI_Demo {\n  grant select on ZI_Demo;\n}\n"
	var created, written, activated bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		path := r.URL.Path
		w.Header().Set("X-CSRF-Token", "TOKEN")
		switch {
		case r.Method == http.MethodPost && path == "/sap/bc/adt/acm/dcl/sources":
			created = true
			if got := r.Header.Get("Content-Type"); got != "application/vnd.sap.adt.dclSource+xml" {
				t.Errorf("content type %q", got)
			}
			for _, want := range []string{
				`<dcl:dclSource xmlns:dcl="http://www.sap.com/adt/acm/dclsources"`,
				`adtcore:name="ZI_DEMO"`, `adtcore:type="DCLS/DL"`, `<adtcore:packageRef adtcore:name="$TMP"/>`,
			} {
				if !strings.Contains(string(body), want) {
					t.Errorf("creation body lacks %s:\n%s", want, body)
				}
			}
			w.WriteHeader(http.StatusCreated)
		case strings.EqualFold(path, object) || strings.EqualFold(path, object+"/source/main"):
			switch {
			case r.URL.Query().Get("_action") == "LOCK":
				_, _ = w.Write([]byte(`<asx:abap xmlns:asx="http://www.sap.com/abapxml" version="1.0"><asx:values><DATA><LOCK_HANDLE>H1</LOCK_HANDLE></DATA></asx:values></asx:abap>`))
			case r.Method == http.MethodPut:
				written = string(body) == source
			case r.Method == http.MethodGet && !created:
				w.WriteHeader(http.StatusNotFound)
			}
		case strings.Contains(path, "/checkruns"):
			_, _ = w.Write([]byte(`<chkrun:checkRunReports xmlns:chkrun="http://www.sap.com/adt/checkrun"/>`))
		case strings.Contains(path, "/activation"):
			activated = strings.Contains(string(body), object)
		case strings.Contains(path, "nodestructure"), strings.Contains(path, "/packages/"):
			_, _ = w.Write([]byte(`<pack:package xmlns:pack="http://www.sap.com/adt/packages" xmlns:adtcore="http://www.sap.com/adt/core" adtcore:name="$TMP"/>`))
		}
	}))
	defer srv.Close()

	file := filepath.Join(t.TempDir(), "zi_demo.dcls.asdcls")
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := NewClient(srv.URL, "user", "pass").DeployFromFile(context.Background(), file, "$TMP", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Success || !created || !written || !activated {
		t.Errorf("created=%v written=%v activated=%v result=%+v", created, written, activated, res)
	}
}
