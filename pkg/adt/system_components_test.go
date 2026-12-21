package adt

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetInstalledComponentsReadsTheFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// As SAP does: only the feed type is acceptable.
		if !strings.Contains(r.Header.Get("Accept"), "application/atom+xml;type=feed") {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><atom:feed xmlns:atom="http://www.w3.org/2005/Atom"><atom:title>Installed Components</atom:title>` +
			`<atom:entry><atom:id>S4CORE</atom:id><atom:title>107;SAPK-10701INS4CORE;0001;S/4HANA Core; one</atom:title></atom:entry>` +
			`<atom:entry><atom:id>HOME</atom:id><atom:title>DEV</atom:title></atom:entry></atom:feed>`))
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL, "u", "p").GetInstalledComponents(t.Context())
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if want := (InstalledComponent{Name: "S4CORE", Release: "107", SupportPack: "0001", Description: "S/4HANA Core; one"}); got[0] != want {
		t.Errorf("got %+v", got[0])
	}
	if got[1] != (InstalledComponent{Name: "HOME", Release: "DEV"}) {
		t.Errorf("got %+v", got[1])
	}
	old, err := parseInstalledComponents([]byte(`<components><component name="S4CORE" release="108" supportPack="0002"/></components>`))
	if err != nil || len(old) != 1 || old[0].SupportPack != "0002" {
		t.Errorf("plain document: %+v %v", old, err)
	}
}
