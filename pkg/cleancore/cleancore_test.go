package cleancore

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "cleancore")
	if err != nil {
		panic(err)
	}
	cacheDir = func() (string, error) { return dir, nil }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func one(t *testing.T, tg Target, typ, name string) Verdict {
	t.Helper()
	v, err := Assess(tg, typ, name)
	if err != nil || len(v) != 1 {
		t.Fatalf("%s %s: %+v %v", tg.ID, name, v, err)
	}
	return v[0]
}

func hasSuccessor(v Verdict, name string, released bool) bool {
	for _, s := range v.Successors {
		if s.Name == name && s.Released == released {
			return true
		}
	}
	return false
}

func TestEveryListIsPacked(t *testing.T) {
	for _, d := range Datasets {
		l, err := Load(d.ID)
		if err != nil || len(l.Entries) < 5000 || l.AsOf < "2026" {
			t.Errorf("%s: %v", d.ID, err)
		}
	}
	if _, err := Load("nope"); err == nil {
		t.Error("an unknown list must be refused")
	}
}

func TestAssess(t *testing.T) {
	public, btp, prem := Target{ID: "public", Cloud: true}, Target{ID: "btp", Cloud: true}, Target{ID: "2023_3"}

	if v := one(t, public, "", "i_product"); v.Level != "A" || !v.Usable {
		t.Errorf("I_PRODUCT: %+v", v)
	}
	if v := one(t, public, "TABL", "MARA"); v.Usable || !hasSuccessor(v, "I_PRODUCT", true) {
		t.Errorf("MARA: %+v", v)
	}
	// The BTP list has no MARA. What replaces it comes from the public list,
	// and is not claimed to be released on BTP.
	if v := one(t, btp, "", "MARA"); v.Usable || v.SuccessorFrom != "public" || !hasSuccessor(v, "I_PRODUCT", false) {
		t.Errorf("MARA on BTP: %+v", v)
	}
	// In both of SAP's lists: not released, and a classic API. That is level B.
	if v := one(t, prem, "", "BAPI_MATERIAL_SAVEDATA"); v.Level != "B" || v.Usable || !hasSuccessor(v, "I_PRODUCTTP_2", true) {
		t.Errorf("BAPI: %+v", v)
	}
	if v := one(t, prem, "", "CL_GUI_ALV_GRID"); v.Level != "B" || v.Usable {
		t.Errorf("ALV grid: %+v", v)
	}
	if v := one(t, public, "", "ZCL_X"); !v.Custom {
		t.Errorf("customer object: %+v", v)
	}
	if v := one(t, public, "", "CL_NOT_THERE"); v.State != "" || v.Usable || v.Level != "C" {
		t.Errorf("unknown object: %+v", v)
	}
}

func TestSearch(t *testing.T) {
	l, err := Load("public")
	if err != nil {
		t.Fatal(err)
	}
	first := func(q, typ string) string {
		hits, total := Search(l, q, typ, 5)
		if len(hits) == 0 || total < len(hits) {
			t.Fatalf("%q: nothing found", q)
		}
		return hits[0].Name
	}
	if got := first("purchase orders", "CDS"); !strings.HasPrefix(got, "I_PURCHASEORDER") {
		t.Errorf("purchase orders: %s", got)
	}
	if got := first("material", "CDS"); got != "I_MATERIAL" && got != "I_PRODUCT" {
		t.Errorf("material: %s", got)
	}
	if hits, _ := Search(l, "  ", "", 5); hits != nil {
		t.Error("an empty query finds nothing")
	}
}

func TestUses(t *testing.T) {
	src := `CLASS zcl_x DEFINITION PUBLIC INHERITING FROM cl_base CREATE PUBLIC.
  PUBLIC SECTION.
    INTERFACES: if_one, zif_two.
    TYPES ty_row TYPE mara.
    METHODS run IMPORTING io_grid TYPE REF TO cl_gui_alv_grid iv_n TYPE i RAISING cx_sy_zerodivide.
ENDCLASS.
CLASS lcl_help DEFINITION. ENDCLASS.
CLASS zcl_x IMPLEMENTATION.
  METHOD run.
    DATA lt TYPE STANDARD TABLE OF marc WITH EMPTY KEY.
    " SELECT * FROM comment_table
    SELECT matnr FROM mard AS a INNER JOIN t001w AS b ON a~werks = b~werks INTO TABLE @DATA(lt_m).
    SELECT * FROM @lt AS x INTO TABLE @DATA(lt_y).
    LOOP AT lt_m INTO DATA(ls) FROM 2. ENDLOOP.
    DELETE lt_m FROM 3.
    DELETE FROM usr02 WHERE bname = 'X'.
    UPDATE vbak SET ernam = 'A'.
    CALL FUNCTION 'BAPI_MATERIAL_SAVEDATA'.
    CALL FUNCTION lv_dynamic.
    cl_salv_table=>factory( ).
    lcl_help=>go( ).
    WRITE 'text FROM nothing'.
  ENDMETHOD.
ENDCLASS.`
	got := map[string]Use{}
	for _, u := range Uses(src) {
		got[u.Name] = u
	}
	for name, typ := range map[string]string{"CL_BASE": "CLAS", "IF_ONE": "INTF", "ZIF_TWO": "INTF", "CL_GUI_ALV_GRID": "", "CX_SY_ZERODIVIDE": "CLAS",
		"MARD": "TABL", "T001W": "TABL", "USR02": "TABL", "BAPI_MATERIAL_SAVEDATA": "FUNC", "CL_SALV_TABLE": "CLAS"} {
		if u, ok := got[name]; !ok || u.Type != typ || !u.Sure {
			t.Errorf("%s: %+v (found %v)", name, u, ok)
		}
	}
	for _, name := range []string{"MARA", "MARC", "VBAK"} {
		if u, ok := got[name]; !ok || u.Sure {
			t.Errorf("%s may be local, so it is not sure: %+v (found %v)", name, u, ok)
		}
	}
	for _, name := range []string{"I", "LCL_HELP", "ZCL_X", "COMMENT_TABLE", "LT", "LV_DYNAMIC", "NOTHING", "2", "3"} {
		if u, ok := got[name]; ok {
			t.Errorf("%s is no global object used here: %+v", name, u)
		}
	}
	if got["MARD"].Line != 12 {
		t.Errorf("line of MARD: %d", got["MARD"].Line)
	}
}

func TestCDSUses(t *testing.T) {
	var names []string
	for _, u := range CDSUses("define view entity ZI_X as select from I_Product as p // from MARA\n inner join mard as d on 1=1\n association [0..1] to I_Plant as _P on 1=1\n association to parent ZI_Y as _Y on 1=1\n composition [0..*] of ZI_Z as _Z { key p.Product }") {
		names = append(names, u.Name)
	}
	if strings.Join(names, " ") != "I_PRODUCT MARD I_PLANT ZI_Y ZI_Z" {
		t.Errorf("got %v", names)
	}
}

func TestRefresh(t *testing.T) {
	body := `{"formatVersion":"1","objectReleaseInfo":[{"tadirObject":"TABL","tadirObjName":"NEWTAB","objectType":"TABL","objectKey":"NEWTAB","state":"released"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "BTP") {
			w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := sourceURL
	sourceURL = srv.URL + "/"
	defer func() {
		sourceURL = old
		listMu.Lock()
		lists = map[string]*List{}
		listMu.Unlock()
		dir, _ := cacheDir()
		os.RemoveAll(dir)
	}()
	if err := Refresh(context.Background(), "public"); err == nil {
		t.Error("a failed download must say so")
	}
	if l, _ := Load("public"); len(l.Find("", "I_PRODUCT")) == 0 {
		t.Error("a failed download must leave the packed list")
	}
	if err := Refresh(context.Background(), "btp"); err != nil {
		t.Fatal(err)
	}
	listMu.Lock()
	delete(lists, "btp") // as another process would read it
	listMu.Unlock()
	if l, _ := Load("btp"); len(l.Entries) != 1 || l.Entries[0].Name != "NEWTAB" {
		t.Errorf("the refreshed list is not used: %d entries", len(l.Entries))
	}
}

func TestPackRoundTrip(t *testing.T) {
	var b bytes.Buffer
	e := []*Entry{{Type: "CDS_STOB", Name: "I_X", TadirType: "DDLS", TadirName: "I_X", State: "released"}}
	if err := Pack(&b, "2026-01-01", map[string][]*Entry{"btp": e, "public": e}); err != nil || b.Len() == 0 {
		t.Fatal(err)
	}
}
