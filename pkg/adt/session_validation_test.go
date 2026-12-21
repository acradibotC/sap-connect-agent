package adt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateSAPSession(t *testing.T) {
	for _, tc := range []struct {
		name               string
		status             int
		contentType, token string
		valid              bool
	}{
		{"authenticated", 200, "application/atomsvc+xml", "token", true},
		{"login page", 200, "text/html", "token", false},
		{"missing csrf", 200, "application/atomsvc+xml", "", false},
		{"redirect", 302, "text/html", "", false},
		{"unauthorized", 401, "text/html", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/sap/bc/adt/core/discovery" || r.Header.Get("X-CSRF-Token") != "fetch" {
					t.Error("wrong discovery request")
				}
				if _, err := r.Cookie("JSESSIONID"); err != nil {
					t.Error("missing candidate cookie")
				}
				w.Header().Set("Content-Type", tc.contentType)
				if tc.token != "" {
					w.Header().Set("X-CSRF-Token", tc.token)
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			got, _ := validateSAPSession(context.Background(), srv.URL, map[string]string{"JSESSIONID": "test"}, false)
			if got != tc.valid {
				t.Fatalf("got %v, want %v", got, tc.valid)
			}
		})
	}
}
