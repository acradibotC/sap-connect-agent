package mcp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/cleancore"
)

func TestCloudListOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://my000001.s4hana.cloud.sap":                     "public",
		"https://guid.abap-web.eu10.hana.ondemand.com":          "btp",
		"https://guid.abap.eu10.hana.ondemand.com:443":          "btp",
		"https://dev.example.local:44300":                       "",
		"https://evil.example/x.s4hana.cloud.sap":               "",
		"https://my000001-api.s4hana.ondemand.com/sap/bc/adt/x": "public",
	} {
		if got := cloudListOf(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestReleaseOfComponents(t *testing.T) {
	for _, c := range []struct{ rel, sp, want string }{
		{"108", "0001", "2023_1"}, {"108", "0000", "2023_0"},
		{"108", "0009", "2023_3"}, {"107", "0002", "2022_2"}, {"109", "0001", "2025_1"}, {"104", "0005", cleancore.Latest},
	} {
		got := releaseOfComponents([]adt.InstalledComponent{{Name: "SAP_BASIS", Release: "758"}, {Name: "S4CORE", Release: c.rel, SupportPack: c.sp}})
		if got.ID != c.want {
			t.Errorf("S4CORE %s SP %s: %s, want %s", c.rel, c.sp, got.ID, c.want)
		}
	}
	if got := releaseOfComponents(nil); got.ID != cleancore.Latest || got.Note == "" {
		t.Errorf("no S4CORE: %+v", got)
	}
}

func releasedServer(t *testing.T) *Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/system/components") {
			w.Write([]byte(`<components><component name="S4CORE" release="108" supportPack="0001"/></components>`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return NewServerWithClient(&Config{BaseURL: srv.URL, Mode: "hyperfocused"}, adt.NewClient(srv.URL, "u", "p"))
}

func releasedCall(t *testing.T, s *Server, params map[string]any) string {
	t.Helper()
	res, handled, err := s.routeAnalysisAction(t.Context(), "analyze", "", "", params)
	if err != nil || !handled {
		t.Fatalf("%v: handled %v, %v", params, handled, err)
	}
	return resultText(res)
}

func TestReleasedCommands(t *testing.T) {
	s := releasedServer(t)

	out := releasedCall(t, s, map[string]any{"type": "released_api", "names": []any{"MARA", "I_PRODUCT", "ZCL_X"}})
	for _, want := range []string{"S/4HANA 2023 FPS01", "TABL MARA: NOT RELEASED", "use CDS_STOB I_PRODUCT", "I_PRODUCT: RELEASED, Clean Core level A", "ZCL_X: a customer object"} {
		if !strings.Contains(out, want) {
			t.Errorf("lookup lacks %q:\n%s", want, out)
		}
	}
	out = releasedCall(t, s, map[string]any{"type": "released_api", "name": "MARA", "system_type": "btp"})
	if !strings.Contains(out, "cannot be used on this system") || !strings.Contains(out, "I_PRODUCT (not released in this system's list)") {
		t.Errorf("BTP:\n%s", out)
	}
	out = releasedCall(t, s, map[string]any{"type": "released_search", "query": "purchase order item", "object_type": "CDS", "max": float64(3)})
	if !strings.Contains(out, "I_PURCHASEORDERITEM") {
		t.Errorf("search:\n%s", out)
	}
	out = releasedCall(t, s, map[string]any{"type": "released_check", "source": "REPORT z.\nDATA x TYPE ty_local.\nSELECT * FROM mara INTO TABLE @DATA(lt).\ncl_gui_alv_grid=>x( ).\nSELECT * FROM i_product INTO TABLE @DATA(l2)."})
	for _, want := range []string{"1 released SAP objects used, 2 to look at", "used in source:3", "CLAS CL_GUI_ALV_GRID: NOT RELEASED (classicAPI), Clean Core level B", "TY_LOCAL"} {
		if !strings.Contains(out, want) {
			t.Errorf("check lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range []map[string]any{
		{"type": "released_api"}, {"type": "released_search"}, {"type": "released_check"},
		{"type": "released_api", "name": "MARA", "system_type": "ecc"}, {"type": "released_api", "name": "MARA", "version": "1909"},
	} {
		if res, _, _ := s.routeAnalysisAction(t.Context(), "analyze", "", "", bad); res == nil || !res.IsError {
			t.Errorf("%v must be refused", bad)
		}
	}
}
