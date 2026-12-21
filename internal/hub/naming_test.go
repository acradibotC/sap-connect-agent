package hub

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const namingYAML = `
status: approved
systems: [dev]
ignore_packages: [ZNEW_RESEARCH]
default: std
variables: {code: "[MV][FR][0-9]{3}"}
scopes:
  std:
    packages: ["ZNEW_*"]
    rules:
      - {type: DDLS, pattern: "^Z[CI]_{code}_[0-9]{2}$", example: ZI_VR001_01}
      - {type: BDEF, same_as: DDLS}
      - {type: TABL, pattern: "^ZM[0-9]{3}[TS]$"}
      - {type: DEVC, pattern: "^ZNEW_FUN_{code}$"}
      - {type: CLAS, pattern: "^ZCL_[A-Z0-9_]{1,25}$"}
  old:
    packages: ["ZDEMO_OLD"]
    rules:
      - {type: DDLS, pattern: "^ZI_OLD_"}
    exceptions: [ZI_LEGACY]
generated:
  - {type: CLAS, pattern: "^ZSC_"}
  - {type: SUSH}
`

func TestNamingReminder(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, ".sap"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(NamingFile)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(dir, "app", "webapp")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	h := &Hub{Project: sub}
	call := func(action, target string, params any) map[string]any {
		return map[string]any{"action": action, "target": target, "params": params}
	}
	obj := func(typ, name, pkg string) map[string]any {
		return call("create", "OBJECT", map[string]any{"object_type": typ, "name": name, "package_name": pkg})
	}
	bad := obj("DDLS/DF", "ZI_SALES", "ZNEW_FUN_VF001")
	if got := h.namingReminder("dev", bad); got != "" {
		t.Fatalf("a project without rules: %q", got)
	}
	write(namingYAML)
	for name, c := range map[string]struct {
		system string
		args   map[string]any
		remind bool
	}{
		"wrong name":              {"dev", bad, true},
		"right name":              {"dev", obj("DDLS/DF", "zi_vr001_01", "ZNEW_FUN_VF001"), false},
		"same_as":                 {"dev", obj("BDEF/BDO", "ZI_SALES", "ZNEW_FUN_VF001"), true},
		"unknown package":         {"dev", obj("DDLS", "ZI_SALES", "ZOTHER"), true},
		"other scope":             {"dev", obj("DDLS", "ZI_OLD_A", "ZDEMO_OLD"), false},
		"exception":               {"dev", obj("DDLS", "ZI_LEGACY", "ZDEMO_OLD"), false},
		"generated":               {"dev", obj("CLAS/OC", "ZSC_X", "ZNEW_A"), false},
		"generated, any name":     {"dev", obj("SUSH", "X", "ZNEW_A"), false},
		"no rule for type":        {"dev", obj("MSAG/N", "ZX", "ZNEW_A"), false},
		"local package":           {"dev", obj("DDLS", "ZI_SALES", "$TMP"), false},
		"ignored package":         {"dev", obj("DDLS", "ZI_SALES", "ZNEW_RESEARCH"), false},
		"other system":            {"erp", bad, false},
		"package":                 {"dev", call("create", "DEVC", map[string]any{"name": "ZNEW_FUN_ABC"}), true},
		"clone":                   {"dev", call("create", "CLONE", map[string]any{"object_type": "CLAS", "source_name": "ZCL_A", "target_name": "ZX", "package": "ZNEW_A"}), true},
		"structure by its source": {"dev", call("create", "STRUCT", map[string]any{"package": "ZNEW_A", "source": "define structure zdemo {"}), true},
		"class with tests":        {"dev", call("create", "CLASS_WITH_TESTS", map[string]any{"class_name": "ZX", "package_name": "ZNEW_A"}), true},
		"name in target":          {"dev", call("create", "TABL ZDEMO", map[string]any{"package": "ZNEW_A"}), true},
		"params as JSON text":     {"dev", call("create", "TABL", `{"name":"ZDEMO","package":"ZNEW_A"}`), true},
		"edit that creates":       {"dev", call("edit", "DDLS ZI_SALES", map[string]any{"package": "ZNEW_A"}), true},
		"edit":                    {"dev", call("edit", "DDLS ZI_SALES", map[string]any{"source": "x"}), false},
		"read":                    {"dev", call("read", "DDLS ZI_SALES", nil), false},
	} {
		got := h.namingReminder(c.system, c.args)
		if (got != "") != c.remind || (c.remind && !strings.HasPrefix(got, "Naming reminder")) {
			t.Errorf("%s: got %q", name, got)
		}
	}
	if got := h.namingReminder("dev", bad); !strings.Contains(got, "ZI_VR001_01") {
		t.Errorf("no example in %q", got)
	}
	write(strings.Replace(namingYAML, "approved", "draft", 1))
	if got := h.namingReminder("dev", bad); got != "" {
		t.Errorf("a draft was applied: %q", got)
	}
	for _, broken := range []string{"scopes: [", strings.Replace(namingYAML, "^Z[CI]_", "^Z(CI]_", 1)} {
		write(broken)
		if got := h.namingReminder("dev", bad); !strings.HasPrefix(got, "Naming rules not checked") {
			t.Errorf("broken rules: %q", got)
		}
	}
}

// TestMain lets the test binary stand in for the sca-m child of a system: it
// answers every SAP call without reaching anything.
func TestMain(m *testing.M) {
	if os.Getenv("HUB_TEST_GUI") != "" {
		fakeGUIServer()
		return
	}
	if os.Getenv("HUB_TEST_CHILD") == "" {
		os.Exit(m.Run())
	}
	s := server.NewMCPServer("child", "test")
	s.AddTool(mcp.NewTool("SAP"), func(_ context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		p, _ := r.GetArguments()["params"].(map[string]any)
		switch p["answer"] {
		case "error":
			return mcp.NewToolResultError("refused"), nil
		case "updated":
			return mcp.NewToolResultText("{\n  \"mode\": \"updated\"\n}"), nil
		}
		return mcp.NewToolResultText("created"), nil
	})
	_ = server.ServeStdio(s)
}

func TestSAPCallCarriesTheReminder(t *testing.T) {
	useTempDir(t)
	t.Setenv("HUB_TEST_CHILD", "1")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".sap"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(NamingFile)), []byte(namingYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := sample()
	sys.Projects = nil
	if err := Save(&Registry{Systems: []System{sys}}); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := &Hub{Pool: NewPool(exe, "test"), Project: dir}
	defer h.Pool.Close()
	for _, c := range []struct {
		action, name, answer string
		remind               bool
	}{
		{"create", "ZI_SALES", "", true},
		{"create", "ZI_VR001_01", "", false},
		{"create", "ZI_SALES", "error", false},
		{"edit", "ZI_SALES", "updated", false},
	} {
		var req mcp.CallToolRequest
		req.Params.Arguments = map[string]any{"system": "dev", "action": c.action, "target": "DDLS " + c.name,
			"params": map[string]any{"package": "ZNEW_FUN_VF001", "answer": c.answer}}
		res, err := h.handleSAP(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError != (c.answer == "error") {
			t.Fatalf("%+v: %s", c, resultText(res))
		}
		b, _ := json.Marshal(res.Content)
		if strings.Contains(string(b), "Naming reminder") != c.remind {
			t.Errorf("%+v: %s", c, b)
		}
	}
}
