package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Hub is the MCP server of the plugin.
type Hub struct {
	Pool    *Pool
	GUI     *GUIPool
	Project string // the folder Claude works in
	UI      *UI
}

// ProjectDir is the folder of the Claude session: CLAUDE_PROJECT_DIR, else
// the working directory the MCP server was started in.
func ProjectDir() string {
	if d := strings.TrimSpace(os.Getenv("CLAUDE_PROJECT_DIR")); d != "" {
		return d
	}
	d, _ := os.Getwd()
	return d
}

// NewServer builds the MCP server. The SAP tool's description lists the
// systems of this project as they are at start; calls always read the
// registry afresh, so a system added later works before the list shows it.
func (h *Hub) NewServer(build string) *server.MCPServer {
	s := server.NewMCPServer("sap-connect", build, server.WithRecovery())
	s.AddTool(mcp.NewTool("SAP",
		mcp.WithDescription(h.sapDescription()),
		mcp.WithString("system", mcp.Required(), mcp.Description("System id, from the list above or sap_systems")),
		mcp.WithString("action", mcp.Required(), mcp.Description("read, edit, create, delete, search, query, grep, test, analyze, debug, system, i18n, revisions, lint, info, help")),
		mcp.WithString("target", mcp.Description("Object as 'TYPE NAME', e.g. 'CLAS ZCL_TEST'; some actions need none")),
		mcp.WithObject("params", mcp.Description("Action-specific parameters")),
	), h.handleSAP)
	if h.GUI != nil {
		s.AddTool(mcp.NewTool("SAP_GUI",
			mcp.WithDescription(h.guiDescription()),
			mcp.WithString("system", mcp.Required(), mcp.Description("System id")),
			mcp.WithString("action", mcp.Required(), mcp.Description("help, or an action of the SAP GUI server such as sap_connect, sap_execute_transaction, sap_read_table")),
			mcp.WithObject("params", mcp.Description("The action's arguments")),
		), h.handleGUI)
	}
	s.AddTool(mcp.NewTool("sap_systems",
		mcp.WithDescription("List the SAP systems this project may use: how each is reached (ADT, SAP GUI), its logon, its permissions and its last connection test. Reads no SAP system."),
		mcp.WithReadOnlyHintAnnotation(true),
	), h.handleSystems)
	s.AddTool(mcp.NewTool("sap_test",
		mcp.WithDescription("Log on to one SAP system and check that ADT answers. May make KeePassXC ask the user for access. Changes nothing on SAP."),
		mcp.WithString("system", mcp.Required(), mcp.Description("System id")),
	), h.handleTest)
	s.AddTool(mcp.NewTool("sap_manage",
		mcp.WithDescription("Start the page where the user edits SAP connections and the rules, skills and templates of each project (with a chat that drafts proposals for the user to accept), and return its address to open in a browser. Connections are changed only there, by the user."),
	), h.handleManage)
	return s
}

func (h *Hub) sapDescription() string {
	var b strings.Builder
	b.WriteString("SAP ABAP development on a live SAP system through ADT: read/edit/create/test/analyze objects.\n")
	b.WriteString("Every call names the system. Call SAP(system=..., action=\"help\") for the actions of a system.\n\n")
	reg, err := Load()
	switch {
	case err != nil:
		fmt.Fprintf(&b, "The connection list cannot be read (%v); call sap_systems.\n", err)
	default:
		vis := reg.Visible(h.Project)
		if len(vis) == 0 {
			b.WriteString("No SAP system is set up for this project yet: call sap_manage and let the user add one.\n")
		}
		for _, s := range vis {
			b.WriteString("- " + s.Summary() + "\n")
		}
	}
	b.WriteString("\nSAP(system=\"dev\", action=\"read\", target=\"CLAS ZCL_TEST\")\n")
	b.WriteString("SAP(system=\"dev\", action=\"edit\", target=\"CLAS ZCL_TEST\", params={\"method\": \"X\", \"source\": \"METHOD x.\\nENDMETHOD.\"})\n")
	b.WriteString("SAP(system=\"dev\", action=\"search\", target=\"ZCL_*\")\n")
	b.WriteString("Passwords come from KeePassXC: if it is locked or asks for access, tell the user; never ask the user for a password.")
	return b.String()
}

func (h *Hub) system(id string) (System, error) {
	reg, err := Load()
	if err != nil {
		return System{}, err
	}
	s, ok := reg.Find(strings.TrimSpace(id))
	if !ok || !s.VisibleIn(h.Project) {
		var ids []string
		for _, v := range reg.Visible(h.Project) {
			ids = append(ids, v.ID)
		}
		if len(ids) == 0 {
			return System{}, fmt.Errorf("%w %q: this project has no SAP system; call sap_manage so the user can add one", errNoSystem, id)
		}
		return System{}, fmt.Errorf("%w %q for this project; available: %s", errNoSystem, id, strings.Join(ids, ", "))
	}
	if s.Disabled {
		return System{}, fmt.Errorf("%s is switched off; the user switches it on on the management page (sap_manage). Do not use another way to reach it", s.ID)
	}
	return *s, nil
}

func (h *Hub) handleSAP(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()
	id, _ := args["system"].(string)
	s, err := h.system(id)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	fwd := map[string]any{}
	for k, v := range args {
		if k != "system" {
			fwd[k] = v
		}
	}
	res, err := h.Pool.Call(ctx, s, fwd)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	// An edit that names a package may still have found the object there.
	if !res.IsError && !strings.Contains(resultText(res), `"mode": "updated"`) {
		if msg := h.namingReminder(s.ID, args); msg != "" {
			res.Content = append(res.Content, mcp.NewTextContent(msg))
		}
	}
	return res, nil
}

type systemView struct {
	System
	Summary  string  `json:"summary"`
	SAPGUI   string  `json:"sapGui,omitempty"`
	LastTest *Status `json:"lastTest,omitempty"`
}

func (h *Hub) handleSystems(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	reg, err := Load()
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	path, _ := RegistryPath()
	status := LoadStatus()
	out := struct {
		Project string       `json:"project"`
		Systems []systemView `json:"systems"`
		Off     []string     `json:"switchedOff,omitempty"`
		Hidden  []string     `json:"hiddenFromThisProject,omitempty"`
		Manage  string       `json:"manage"`
	}{Project: h.Project, Manage: "call sap_manage; the registry (" + path + ") is edited only by the user, on that page"}
	for _, s := range reg.Systems {
		if !s.VisibleIn(h.Project) {
			out.Hidden = append(out.Hidden, s.ID)
			continue
		}
		if s.Disabled {
			out.Off = append(out.Off, s.ID)
			continue
		}
		v := systemView{System: s, Summary: s.Summary()}
		if s.GUILogonEntry != "" && h.GUI != nil {
			v.SAPGUI = "SAP_GUI tool, SAP Logon entry " + s.GUILogonEntry
			if err := h.GUI.GUIReady(); err != nil {
				v.SAPGUI = "not on this computer: " + err.Error()
			}
		}
		if st, ok := status[s.ID]; ok {
			v.LastTest = &st
		}
		out.Systems = append(out.Systems, v)
	}
	return mcp.NewToolResultJSON(out)
}

func (h *Hub) handleTest(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id, _ := req.GetArguments()["system"].(string)
	s, err := h.system(id)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	st := h.Pool.Test(ctx, s)
	_ = SaveStatus(s.ID, st)
	b, _ := json.Marshal(st)
	if !st.OK {
		return mcp.NewToolResultError(string(b)), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}

func (h *Hub) handleManage(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if h.UI == nil {
		return mcp.NewToolResultError("the management page is not available in this server"), nil
	}
	rememberProject(h.Project)
	u, err := h.UI.Ensure()
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText("Open " + u + " in a browser (the address carries a one-time key; it works only on this computer). The user adds or edits connections there; new systems work at once, and the SAP tool's list updates when the MCP server is reconnected."), nil
}
