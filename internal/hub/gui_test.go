package hub

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// fakeGUIServer stands in for mcp-sap-gui: it knows a session's client, asks
// before a save, and records the arguments it got.
func fakeGUIServer() {
	readOnly := false
	for _, a := range os.Args {
		readOnly = readOnly || a == "--read-only"
	}
	s := server.NewMCPServer("fake-gui", "test", server.WithInstructions("Fake SAP GUI rules."))
	connected := ""
	s.AddTool(mcp.NewTool("sap_connect", mcp.WithString("system_description")), func(_ context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		connected, _ = r.GetArguments()["system_description"].(string)
		return mcp.NewToolResultText(`{"connected":` + q(connected) + `}`), nil
	})
	s.AddTool(mcp.NewTool("sap_get_session_info"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		client := os.Getenv("FAKE_CLIENT")
		return mcp.NewToolResultText(`{"system_name":"DEV","client":` + q(client) + `}`), nil
	})
	s.AddTool(mcp.NewTool("sap_disconnect"), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		connected = ""
		return mcp.NewToolResultText(`{"disconnected":true}`), nil
	})
	s.AddTool(mcp.NewTool("sap_read_field", mcp.WithString("field_id")), func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return mcp.NewToolResultText(`{"value":"x","entry":` + q(connected) + `,"readOnly":` + map[bool]string{true: "true", false: "false"}[readOnly] + `}`), nil
	})
	s.AddTool(mcp.NewTool("sap_send_key", mcp.WithString("key")), func(_ context.Context, r mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if r.Params.InputResponses == nil {
			return server.NewInputRequestBuilder("s1").Elicit("save", mcp.ElicitationParams{Message: "Save the document?",
				RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{}}}).ToolResult(), nil
		}
		resp := r.Params.InputResponses
		_ = resp.DecodeFor(mcp.InputRequests{"save": {Method: mcp.MethodElicitationCreate}})
		if a := resp["save"].Elicitation; a != nil && a.Action == mcp.ElicitationResponseActionAccept {
			return mcp.NewToolResultText(`{"saved":true}`), nil
		}
		return mcp.NewToolResultError("declined by the user"), nil
	})
	_ = server.ServeStdio(s)
}

func TestSAPGUI(t *testing.T) {
	useTempDir(t)
	dev := sample()
	dev.Projects = nil
	dev.GUILogonEntry = "DEV - Development"
	ro := sample()
	ro.ID, ro.Projects, ro.ReadOnly, ro.GUILogonEntry = "prd", nil, true, "PRD"
	noGUI := sample()
	noGUI.ID, noGUI.Projects = "adt", nil
	if err := Save(&Registry{Systems: []System{dev, ro, noGUI}}); err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	t.Setenv("HUB_TEST_GUI", "1")
	t.Setenv("FAKE_CLIENT", "100")
	g := NewGUIPool("test")
	g.Command = exe
	defer g.Close()
	h := &Hub{GUI: g, Project: t.TempDir()}
	call := func(system, action string, params map[string]any) *mcp.CallToolResult {
		t.Helper()
		var req mcp.CallToolRequest
		req.Params.Arguments = map[string]any{"system": system, "action": action, "params": params}
		res, err := h.handleGUI(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	text := func(r *mcp.CallToolResult) string { b, _ := json.Marshal(r.Content); return string(b) }

	if r := call("adt", "help", nil); !r.IsError || !strings.Contains(text(r), "no SAP Logon entry") {
		t.Fatalf("a system without SAP Logon entry: %s", text(r))
	}
	if r := call("dev", "help", nil); r.IsError || !strings.Contains(text(r), "sap_send_key(key)") || !strings.Contains(text(r), "Fake SAP GUI rules.") {
		t.Fatalf("help: %s", text(r))
	}
	if r := call("dev", "sap_read_field", map[string]any{"field_id": "x"}); !r.IsError || !strings.Contains(text(r), "no SAP GUI session") {
		t.Fatalf("a call before connect went through: %s", text(r))
	}
	// The registry, not Claude, names the SAP Logon entry.
	if r := call("dev", "sap_connect", map[string]any{"system_description": "PRD"}); r.IsError {
		t.Fatalf("connect: %s", text(r))
	}
	if r := call("dev", "sap_read_field", map[string]any{"field_id": "x"}); r.IsError || !strings.Contains(text(r), `\"entry\":\"DEV - Development\"`) || !strings.Contains(text(r), `\"readOnly\":false`) {
		t.Fatalf("read: %s", text(r))
	}

	// A save asks the user: the question goes out, the answer comes back.
	ask := call("dev", "sap_send_key", map[string]any{"key": "F11"})
	if ask.ResultType != mcp.ResultTypeInputRequired || ask.RequestState == "" || ask.InputRequests["confirm"].Elicitation.Message != "Save the document?" {
		t.Fatalf("no question passed on: %+v", ask)
	}
	answer := func(state string, action mcp.ElicitationResponseAction) *mcp.CallToolResult {
		t.Helper()
		var req mcp.CallToolRequest
		req.Params.RequestState = state
		req.Params.InputResponses = mcp.InputResponses{"confirm": mcp.NewElicitationInputResponse(mcp.ElicitationResult{ElicitationResponse: mcp.ElicitationResponse{Action: action}})}
		res, err := h.handleGUI(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if r := answer(ask.RequestState, mcp.ElicitationResponseActionAccept); r.IsError || !strings.Contains(text(r), "saved") {
		t.Fatalf("accepted save: %s", text(r))
	}
	if r := answer(ask.RequestState, mcp.ElicitationResponseActionAccept); !r.IsError || !strings.Contains(text(r), "no longer open") {
		t.Fatalf("an answer was used twice: %s", text(r))
	}
	ask = call("dev", "sap_send_key", map[string]any{"key": "F11"})
	if r := answer(ask.RequestState, mcp.ElicitationResponseActionDecline); !r.IsError || !strings.Contains(text(r), "declined") {
		t.Fatalf("declined save: %s", text(r))
	}

	// A session of another client is released.
	t.Setenv("FAKE_CLIENT", "200")
	g.Close()
	if r := call("dev", "sap_connect", nil); !r.IsError || !strings.Contains(text(r), `client \"200\", not client 100`) {
		t.Fatalf("wrong client: %s", text(r))
	}
	if r := call("dev", "sap_read_field", map[string]any{"field_id": "x"}); !r.IsError {
		t.Fatal("a call went through on a released session")
	}

	// A read-only system runs SAP GUI read-only.
	t.Setenv("FAKE_CLIENT", "100")
	if r := call("prd", "sap_connect", nil); r.IsError || !strings.Contains(text(r), "read-only") {
		t.Fatalf("read-only connect: %s", text(r))
	}
	if r := call("prd", "sap_read_field", map[string]any{"field_id": "x"}); !strings.Contains(text(r), `\"readOnly\":true`) {
		t.Fatalf("read-only child: %s", text(r))
	}
	if r := call("dev", "rm -rf", nil); !r.IsError {
		t.Fatal("an unknown action was passed on")
	}
	if !strings.Contains(h.guiDescription(), `dev (SAP Logon "DEV - Development")`) {
		t.Fatal(h.guiDescription())
	}
}
