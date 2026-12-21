package adt

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSmartFormReportSourceEmbedsXMLAndData(t *testing.T) {
	xml := []byte(strings.Repeat("<a>ü</a>", 100))
	src := smartFormReportSource("ZTEMP_SF_00000001", "ZSF_X", "$TMP", "LOPL", true, true, xml, []byte("IV_A=1\n"))
	for _, want := range []string{
		"REPORT ZTEMP_SF_00000001 LINE-SIZE 1023",
		"gc_form   TYPE tdsfname  VALUE 'ZSF_X'",
		"gc_pack   TYPE devclass  VALUE '$TMP'",
		"gc_import TYPE abap_bool VALUE 'X'",
		"gc_run    TYPE abap_bool VALUE 'X'",
		"APPEND `" + base64.StdEncoding.EncodeToString([]byte("IV_A=1\n")) + "` TO gt_dat.",
		"lcl_sf=>main( ).",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("source lacks %q", want)
		}
	}
	src = strings.NewReplacer("{{DELETE}}", " ", "{{EXPORT}}", " ").Replace(src)
	if strings.Contains(src, "{{") {
		t.Errorf("a placeholder was left in the source")
	}
	var b64 strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if strings.HasSuffix(line, "` TO gt_xml.") {
			lit := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "APPEND `"), "` TO gt_xml.")
			if len(lit) > 255 {
				t.Fatalf("a literal of %d characters: ABAP allows 255", len(lit))
			}
			b64.WriteString(lit)
		}
	}
	got, err := base64.StdEncoding.DecodeString(b64.String())
	if err != nil || string(got) != string(xml) {
		t.Fatalf("the XML does not come back from the literals: %v", err)
	}
}

func TestParseSmartFormOutput(t *testing.T) {
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.3 demo"))
	out := " VSPSF:LOG:Stored ZSF_X (insert) in $TMP, active.  \n" +
		"VSPSF:STORED:\nVSPSF:FM:/1BCDWB/SF00000999\nVSPSF:PAGES:2\n" +
		"VSPSF:PDF:" + pdf[:8] + "\nVSPSF:PDF:" + pdf[8:] + "\nVSPSF:END:\n"
	var r SmartFormResult
	parseSmartFormOutput(out, &r)
	if !r.OK() || !r.Stored || r.FunctionModule != "/1BCDWB/SF00000999" || r.Pages != 2 || string(r.PDF) != "%PDF-1.3 demo" {
		t.Fatalf("parsed %+v", r)
	}
	if len(r.Log) != 1 || r.Log[0] != "Stored ZSF_X (insert) in $TMP, active." {
		t.Fatalf("log %q", r.Log)
	}

	var cut SmartFormResult
	parseSmartFormOutput("VSPSF:LOG:Stored\nsome dump text\n", &cut)
	if cut.OK() || cut.Raw == "" {
		t.Fatalf("a run without END must fail and keep the list: %+v", cut)
	}
}

func TestDeploySmartFormGates(t *testing.T) {
	c := NewClient("https://sap.example.invalid", "u", "p", WithSafety(SafetyConfig{ReadOnly: true}))
	if _, err := c.DeploySmartForm(t.Context(), SmartFormOptions{Form: "ZSF_X", XML: []byte("<x/>")}); err == nil {
		t.Fatal("read-only must refuse the upload")
	}
	c = NewClient("https://sap.example.invalid", "u", "p")
	if _, err := c.DeploySmartForm(t.Context(), SmartFormOptions{Form: "ZSF_X", XML: []byte("<x/>"), Package: "ZPROD"}); err == nil || !strings.Contains(err.Error(), "local package") {
		t.Fatalf("a transportable package must be refused, got %v", err)
	}
	if _, err := c.DeploySmartForm(t.Context(), SmartFormOptions{Form: "ZSF_X'; DELETE", XML: []byte("<x/>")}); err == nil {
		t.Fatal("a name with quotes must be refused")
	}
	if _, err := c.DeploySmartForm(t.Context(), SmartFormOptions{Form: "ZSF_X"}); err == nil {
		t.Fatal("nothing to do must be refused")
	}
	if _, err := c.DeploySmartForm(t.Context(), SmartFormOptions{Form: "ZSF_X", Delete: true, WantPDF: true}); err == nil {
		t.Fatal("delete together with a run must be refused")
	}
	c = NewClient("https://sap.example.invalid", "u", "p", WithSafety(SafetyConfig{ReadOnly: true}))
	if _, err := c.DeploySmartForm(t.Context(), SmartFormOptions{Form: "ZSF_X", Delete: true}); err == nil {
		t.Fatal("read-only must refuse the delete")
	}
}

func TestSmartFormExport(t *testing.T) {
	src := smartFormReportSource("ZTEMP_SF_00000002", "SF_EXAMPLE_01", "$TMP", "LOPL", false, false, nil, nil)
	src = strings.NewReplacer("{{DELETE}}", " ", "{{EXPORT}}", "X").Replace(src)
	for _, want := range []string{"gc_export TYPE abap_bool VALUE 'X'", "IF gc_export = abap_true.", "lo_form->xml_download("} {
		if !strings.Contains(src, want) {
			t.Errorf("source lacks %q", want)
		}
	}
	if strings.Contains(src, "{{") {
		t.Errorf("a placeholder was left in the source")
	}

	xml := base64.StdEncoding.EncodeToString([]byte(`<?xml version="1.0"?><sf:SMARTFORM/>`))
	var r SmartFormResult
	parseSmartFormOutput("VSPSF:LOG:Exported SF_EXAMPLE_01: 38 bytes.\nVSPSF:XML:"+xml[:10]+"\nVSPSF:XML:"+xml[10:]+"\nVSPSF:END:\n", &r)
	if !r.OK() || string(r.XML) != `<?xml version="1.0"?><sf:SMARTFORM/>` || r.PDF != nil {
		t.Fatalf("parsed %+v", r)
	}

	c := NewClient("https://sap.example.invalid", "u", "p")
	for _, o := range []SmartFormOptions{
		{Form: "SF_EXAMPLE_01", Export: true, WantPDF: true},
		{Form: "SF_EXAMPLE_01", Export: true, Delete: true},
		{Form: "SF_EXAMPLE_01", Export: true, XML: []byte("<x/>")},
	} {
		if _, err := c.DeploySmartForm(t.Context(), o); err == nil || !strings.Contains(err.Error(), "export is asked alone") {
			t.Fatalf("%+v must be refused, got %v", o, err)
		}
	}
	ro := NewClient("https://sap.example.invalid", "u", "p", WithSafety(SafetyConfig{ReadOnly: true}))
	if _, err := ro.DeploySmartForm(t.Context(), SmartFormOptions{Form: "SF_EXAMPLE_01", Export: true}); err == nil {
		t.Fatal("read-only must refuse the export: it runs a temporary report")
	}
}
