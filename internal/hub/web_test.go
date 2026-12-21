package hub

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebServesIndexWithStrictCSP(t *testing.T) {
	mux := http.NewServeMux()
	webRoutes(mux)
	for _, p := range []string{"/next/", "/next/systems", "/next/projects/x"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("%s: %d %q", p, rec.Code, rec.Body.String())
		}
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "http") {
			t.Fatalf("%s: csp %q", p, csp)
		}
	}
}

func TestWebStaysInsideDist(t *testing.T) {
	mux := http.NewServeMux()
	webRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/next/../ui.go", nil))
	if strings.Contains(rec.Body.String(), "package hub") {
		t.Fatal("a path outside the build was served")
	}
}

func TestRootIsTheDashboardAndTheOldPagesStay(t *testing.T) {
	u := &UI{}
	h := u.handler("127.0.0.1:0", "k")
	get := func(p string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Host = "127.0.0.1:0"
		h.ServeHTTP(rec, req)
		return rec
	}
	root := get("/")
	if root.Code != http.StatusOK || !strings.Contains(root.Header().Get("Content-Security-Policy"), "script-src 'self'") || strings.Contains(root.Body.String(), "sap-ui-core") {
		t.Fatalf("/ must be the built dashboard: %d %q", root.Code, root.Header().Get("Content-Security-Policy"))
	}
	if old := get("/classic5"); old.Code != http.StatusOK || !strings.Contains(old.Body.String(), "sap-ui-core") {
		t.Fatalf("/classic5 must be the OpenUI5 page: %d", old.Code)
	}
	if plain := get("/classic"); plain.Code != http.StatusOK {
		t.Fatalf("/classic: %d", plain.Code)
	}
}
