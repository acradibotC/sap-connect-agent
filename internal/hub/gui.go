package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// SAP GUI for Windows is reached through mcp-sap-gui (MIT, run by uv), one
// child per system, started on first use. The hub decides which system a
// call may reach, opens that system's SAP Logon entry, checks the client of
// the session, and runs the child read-only when the system is read-only.
// The child asks the user before a save; the hub passes that question to
// Claude Code and the answer back.

// GUIPackage is the mcp-sap-gui release the hub runs.
const GUIPackage = "mcp-sap-gui[screenshots]==0.6.3"

const (
	guiStartTimeout = 3 * time.Minute // the first start downloads Python and the package
	guiCallTimeout  = 10 * time.Minute
	guiAnswerWait   = 10 * time.Minute
)

// GUIPool runs the SAP GUI children.
type GUIPool struct {
	Build string
	// Command and Args start a child; empty means uvx with GUIPackage. Tests
	// set them.
	Command string
	Args    []string

	mu       sync.Mutex
	children map[string]*guiChild
	ops      map[string]*guiOp
}

type guiChild struct {
	key  string
	c    *client.Client
	done chan struct{}
	call sync.Mutex // one call at a time: the child drives one GUI session
	cur  *guiOp     // the call in progress, for questions to the user
	// client the session was checked for; empty until a connect succeeded
	verified     string
	instructions string
}

// guiOp is one SAP_GUI call, which may outlive a tool call of the hub when
// the child asks the user something.
type guiOp struct {
	id       string
	child    *guiChild
	ask      chan mcp.ElicitationParams
	answer   chan *mcp.ElicitationResult
	done     chan *mcp.CallToolResult
	asked    mcp.InputRequests
	deadline time.Time
}

// NewGUIPool returns an empty pool.
func NewGUIPool(build string) *GUIPool {
	return &GUIPool{Build: build, children: map[string]*guiChild{}, ops: map[string]*guiOp{}}
}

// uvxPath finds uvx: VSP_UVX, PATH, then uv's default folder.
func uvxPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("VSP_UVX")); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("uvx"); err == nil {
		return p, nil
	}
	if h, err := os.UserHomeDir(); err == nil {
		name := "uvx"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		p := filepath.Join(h, ".local", "bin", name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("uv is not installed, so SAP GUI cannot be reached: the user installs it (winget install astral-sh.uv) and starts a new session")
}

// GUIReady says whether this computer can run the SAP GUI part.
func (g *GUIPool) GUIReady() error {
	if g.Command != "" {
		return nil
	}
	if runtime.GOOS != "windows" {
		return errors.New("SAP GUI scripting needs SAP GUI for Windows")
	}
	_, err := uvxPath()
	return err
}

func (g *GUIPool) childArgs(s System) (string, []string, error) {
	cmd, args := g.Command, append([]string{}, g.Args...)
	if cmd == "" {
		p, err := uvxPath()
		if err != nil {
			return "", nil, err
		}
		cmd, args = p, []string{GUIPackage}
		if d, err := Dir(); err == nil {
			args = append(args, "--audit-log", filepath.Join(d, "sap-gui-audit.jsonl"))
		}
	}
	if s.ReadOnly {
		args = append(args, "--read-only")
	}
	return cmd, args, nil
}

func (g *GUIPool) child(ctx context.Context, s System) (*guiChild, error) {
	cmd, args, err := g.childArgs(s)
	if err != nil {
		return nil, err
	}
	key := s.ID + "\x00" + cmd + "\x00" + strings.Join(args, "\x00")
	g.mu.Lock()
	ch := g.children[s.ID]
	if ch != nil {
		select {
		case <-ch.done:
			ch = nil
		default:
			if ch.key != key {
				_ = ch.c.Close()
				ch = nil
			}
		}
	}
	g.mu.Unlock()
	if ch != nil {
		return ch, nil
	}
	ch = &guiChild{key: key, done: make(chan struct{})}
	cmdFunc := func(ctx context.Context, command string, env []string, args []string) (*exec.Cmd, error) {
		c := exec.Command(command, args...)
		c.Env, c.Dir = env, os.TempDir()
		return c, nil
	}
	tr := transport.NewStdioWithOptions(cmd, childEnv(), args, transport.WithCommandFunc(cmdFunc), transport.WithCommandStderrWriter(&tailWriter{}))
	// mcp-sap-gui speaks only the newest protocol, and its first start (uv
	// fetching Python and the package) outlasts the default probe wait.
	c := client.NewClient(tr, client.WithElicitationHandler(elicitForward{ch}), client.WithDiscoverTimeout(guiStartTimeout))
	sctx, cancel := context.WithTimeout(ctx, guiStartTimeout)
	defer cancel()
	if err := c.Start(context.Background()); err != nil {
		return nil, fmt.Errorf("starting SAP GUI tools: %w", err)
	}
	c.OnConnectionLost(func(error) { closeOnce(ch.done) })
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "vsp-hub", Version: g.Build}
	ir, err := c.Initialize(sctx, init)
	if err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("starting SAP GUI tools (the first start downloads them and can take a minute): %w", err)
	}
	ch.c, ch.instructions = c, ir.Instructions
	g.mu.Lock()
	defer g.mu.Unlock()
	if old := g.children[s.ID]; old != nil && old.key == key {
		select {
		case <-old.done:
		default:
			_ = c.Close()
			return old, nil
		}
	}
	g.children[s.ID] = ch
	return ch, nil
}

// Close stops every SAP GUI child.
func (g *GUIPool) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for id, ch := range g.children {
		_ = ch.c.Close()
		delete(g.children, id)
	}
}

// elicitForward hands a child's question to the call in progress.
type elicitForward struct{ ch *guiChild }

func (e elicitForward) Elicit(ctx context.Context, req mcp.ElicitationRequest) (*mcp.ElicitationResult, error) {
	op := e.ch.cur
	if op == nil {
		return &mcp.ElicitationResult{ElicitationResponse: mcp.ElicitationResponse{Action: mcp.ElicitationResponseActionDecline}}, nil
	}
	select {
	case op.ask <- req.Params:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case a := <-op.answer:
		return a, nil
	case <-time.After(guiAnswerWait):
		return &mcp.ElicitationResult{ElicitationResponse: mcp.ElicitationResponse{Action: mcp.ElicitationResponseActionCancel}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func newOpID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "gui-" + hex.EncodeToString(b)
}

// start runs one call on the child in the background.
func (g *GUIPool) start(ch *guiChild, tool string, args map[string]any, after func(*mcp.CallToolResult) *mcp.CallToolResult) *guiOp {
	op := &guiOp{id: newOpID(), child: ch, ask: make(chan mcp.ElicitationParams), answer: make(chan *mcp.ElicitationResult, 1), done: make(chan *mcp.CallToolResult, 1)}
	go func() {
		ch.call.Lock()
		ch.cur = op
		defer func() { ch.cur = nil; ch.call.Unlock() }()
		ctx, cancel := context.WithTimeout(context.Background(), guiCallTimeout)
		defer cancel()
		var req mcp.CallToolRequest
		req.Params.Name, req.Params.Arguments = tool, args
		res, err := ch.c.CallTool(ctx, req)
		if err != nil {
			res = mcp.NewToolResultError(fmt.Sprintf("SAP GUI: %v", err))
		}
		if after != nil && !res.IsError {
			res = after(res)
		}
		op.done <- res
	}()
	return op
}

// await waits for the call to end or to ask the user something. A question
// goes back to Claude Code as a request for input, keyed by the op; the
// answer comes with Claude Code's retry of the same tool call.
func (g *GUIPool) await(ctx context.Context, op *guiOp) (*mcp.CallToolResult, error) {
	select {
	case res := <-op.done:
		g.forget(op)
		return res, nil
	case q := <-op.ask:
		op.asked = mcp.InputRequests{"confirm": {Method: mcp.MethodElicitationCreate, Elicitation: &q}}
		op.deadline = time.Now().Add(guiAnswerWait)
		g.mu.Lock()
		g.ops[op.id] = op
		g.mu.Unlock()
		return server.NewInputRequestBuilder(op.id).Elicit("confirm", q).ToolResult(), nil
	case <-ctx.Done():
		return mcp.NewToolResultError("SAP GUI: the call was stopped; the SAP GUI action may still finish"), nil
	}
}

func (g *GUIPool) forget(op *guiOp) {
	g.mu.Lock()
	delete(g.ops, op.id)
	for id, o := range g.ops {
		if time.Now().After(o.deadline) {
			delete(g.ops, id)
		}
	}
	g.mu.Unlock()
}

// resume passes the user's answer to the call that asked.
func (g *GUIPool) resume(ctx context.Context, p mcp.MultiRoundTripParams) (*mcp.CallToolResult, error) {
	g.mu.Lock()
	op := g.ops[p.RequestState]
	delete(g.ops, p.RequestState)
	g.mu.Unlock()
	if op == nil {
		return mcp.NewToolResultError("SAP GUI: this answer belongs to a question that is no longer open; nothing was done with it"), nil
	}
	resp := p.InputResponses
	if err := resp.DecodeFor(op.asked); err != nil {
		return nil, err
	}
	a := &mcp.ElicitationResult{ElicitationResponse: mcp.ElicitationResponse{Action: mcp.ElicitationResponseActionDecline}}
	if r, ok := resp["confirm"]; ok && r.Elicitation != nil {
		a = r.Elicitation
	}
	op.answer <- a
	return g.await(ctx, op)
}

// --- the SAP_GUI tool -----------------------------------------------------------

// guiConnect are the child's tools that attach a GUI session.
var guiConnect = map[string]bool{"sap_connect": true, "sap_connect_existing": true}

// guiFree are the child's tools that need no checked session of the system.
var guiFree = map[string]bool{"sap_list_connections": true, "sap_get_transaction_guide": true, "sap_get_workflow_guide": true, "sap_disconnect": true}

func (h *Hub) guiDescription() string {
	var b strings.Builder
	b.WriteString("SAP GUI for Windows, for what ADT cannot do (SPRO, SM30, Smart Forms, a transaction with no ADT editor). Prefer the SAP tool whenever it can do the job.\n")
	b.WriteString("SAP_GUI(system, action, params): action is a tool of the SAP GUI server, params its arguments. action=\"help\" lists the actions and how to use them; read it once per session first.\n")
	b.WriteString("Start with action=\"sap_connect\" (opens the system's SAP Logon entry; the user logs on if SAP asks) or \"sap_connect_existing\" (attaches an open session of the system). Saves are confirmed by the user.\n")
	if err := h.GUI.GUIReady(); err != nil {
		b.WriteString("Not available on this computer: " + err.Error() + "\n")
	}
	if reg, err := Load(); err == nil {
		var ids []string
		for _, s := range reg.Visible(h.Project) {
			if s.GUILogonEntry != "" && !s.Disabled {
				ids = append(ids, fmt.Sprintf("%s (SAP Logon %q)", s.ID, s.GUILogonEntry))
			}
		}
		if len(ids) == 0 {
			b.WriteString("No system of this project has an SAP Logon entry yet; the user adds it on the management page (sap_manage).")
		} else {
			b.WriteString("Systems: " + strings.Join(ids, ", "))
		}
	}
	return b.String()
}

func (h *Hub) handleGUI(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if req.Params.RequestState != "" {
		return h.GUI.resume(ctx, req.Params.MultiRoundTripParams)
	}
	args := req.GetArguments()
	id, _ := args["system"].(string)
	action, _ := args["action"].(string)
	params, _ := args["params"].(map[string]any)
	if s, ok := args["params"].(string); ok && s != "" {
		if err := json.Unmarshal([]byte(s), &params); err != nil {
			return mcp.NewToolResultError("params must be an object"), nil
		}
	}
	if params == nil {
		params = map[string]any{}
	}
	s, err := h.system(id)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if s.GUILogonEntry == "" {
		return mcp.NewToolResultError(fmt.Sprintf("%s has no SAP Logon entry, so it has no SAP GUI channel; the user adds the entry on the management page (sap_manage)", s.ID)), nil
	}
	if err := h.GUI.GUIReady(); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	ch, err := h.GUI.child(ctx, s)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if action == "" || action == "help" {
		return h.guiHelp(ctx, ch, s)
	}
	if !strings.HasPrefix(action, "sap_") {
		return mcp.NewToolResultError(fmt.Sprintf("unknown action %q; action=\"help\" lists them", action)), nil
	}
	switch action {
	case "sap_connect":
		// The registry decides which SAP Logon entry this system opens.
		params["system_description"] = s.GUILogonEntry
		ch.verified = ""
	case "sap_connect_existing":
		ch.verified = ""
	}
	if !guiConnect[action] && !guiFree[action] && ch.verified == "" {
		return mcp.NewToolResultError(fmt.Sprintf("no SAP GUI session of %s is attached yet: start with action sap_connect or sap_connect_existing", s.ID)), nil
	}
	var after func(*mcp.CallToolResult) *mcp.CallToolResult
	if guiConnect[action] {
		after = func(res *mcp.CallToolResult) *mcp.CallToolResult { return h.checkGUISession(ch, s, res) }
	}
	return h.GUI.await(ctx, h.GUI.start(ch, action, params, after))
}

// checkGUISession reads the attached session's system and client and refuses
// to go on with a session of another client than the system's.
func (h *Hub) checkGUISession(ch *guiChild, s System, res *mcp.CallToolResult) *mcp.CallToolResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	var req mcp.CallToolRequest
	req.Params.Name = "sap_get_session_info"
	info, err := ch.c.CallTool(ctx, req)
	if err != nil || info.IsError {
		return mcp.NewToolResultError("SAP GUI: the attached session could not be read; nothing else was done")
	}
	var si struct {
		System string `json:"system_name"`
		Client string `json:"client"`
	}
	text := resultText(info)
	_ = json.Unmarshal([]byte(text), &si)
	if s.Client != "" && si.Client != s.Client {
		var d mcp.CallToolRequest
		d.Params.Name = "sap_disconnect"
		_, _ = ch.c.CallTool(ctx, d)
		return mcp.NewToolResultError(fmt.Sprintf("SAP GUI: the session attached is client %q, not client %s of %s; it was released. Ask the user to open the right system or to fix the system's entry", si.Client, s.Client, s.ID))
	}
	ch.verified = si.Client + "|" + si.System
	if s.ReadOnly {
		res.Content = append(res.Content, mcp.NewTextContent("This system is read-only for Claude: SAP GUI runs with --read-only and refuses writes."))
	}
	return res
}

// guiHelp lists the child's actions with their arguments, short.
func (h *Hub) guiHelp(ctx context.Context, ch *guiChild, s System) (*mcp.CallToolResult, error) {
	lctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tools, err := ch.c.ListTools(lctx, mcp.ListToolsRequest{})
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "SAP GUI actions for %s (SAP Logon %q). Call SAP_GUI(system=%q, action=<name>, params={...}).\n", s.ID, s.GUILogonEntry, s.ID)
	b.WriteString("sap_connect needs no params here: the hub fills in the SAP Logon entry. After a connect the hub checks the client of the session.\n")
	if ch.instructions != "" {
		b.WriteString("\n" + ch.instructions + "\n")
	}
	b.WriteString("\nActions:\n")
	sort.Slice(tools.Tools, func(i, j int) bool { return tools.Tools[i].Name < tools.Tools[j].Name })
	for _, t := range tools.Tools {
		var ps []string
		for name := range t.InputSchema.Properties {
			if name == "ctx" {
				continue
			}
			ps = append(ps, name)
		}
		sort.Strings(ps)
		desc, _, _ := strings.Cut(strings.TrimSpace(t.Description), "\n")
		fmt.Fprintf(&b, "- %s(%s): %s\n", t.Name, strings.Join(ps, ", "), desc)
	}
	return mcp.NewToolResultText(b.String()), nil
}
