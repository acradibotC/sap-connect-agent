// Package mcp provides the MCP server implementation for ABAP ADT tools.
// handlers_debugger.go contains handlers for WebSocket-based debugging (via ZADT_VSP).
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/saprfc"
)

// routeDebuggerAction routes "debug" sub-actions for the WebSocket-based debugger.
func (s *Server) routeDebuggerAction(ctx context.Context, action, objectType, objectName string, params map[string]any) (*mcp.CallToolResult, bool, error) {
	if action != "debug" {
		return nil, false, nil
	}
	switch objectType {
	case "SET_BREAKPOINT":
		return s.callHandler(ctx, s.handleSetBreakpoint, params)
	case "GET_BREAKPOINTS":
		return s.callHandler(ctx, s.handleGetBreakpoints, params)
	case "DELETE_BREAKPOINT":
		return s.callHandler(ctx, s.handleDeleteBreakpoint, params)
	case "CALL_RFC":
		return s.callHandler(ctx, s.handleCallRFC, params)
	case "MOVE":
		return s.callHandler(ctx, s.handleMoveObject, params)
	}
	return nil, false, nil
}

// --- Debugger Session Handlers (WebSocket-based via ZADT_VSP) ---
// All breakpoint operations use WebSocket for reliable CSRF-free communication.

// ensureDebugWSClient ensures WebSocket debug client is connected.
func (s *Server) ensureDebugWSClient(ctx context.Context) error {
	if s.debugWSClient != nil && s.debugWSClient.IsConnected() {
		return nil
	}

	// Built from the ADT client, so the upgrade carries the session that
	// client holds at this moment (including the last refresh an HTTP call
	// made; building it does not re-authenticate), or its password without one.
	s.debugWSClient = s.adtClient.NewDebugWebSocketClient()

	return s.debugWSClient.Connect(ctx)
}

// The breakpoint half of the debugger, through SAP's own ADT resource on the
// session the server holds. It replaced two earlier routes: the stateless REST
// client, which answered 403 because a CSRF token cannot survive a session it
// does not have, and the ZADT_VSP WebSocket, which existed to supply the session
// the stateless client lacked. Neither is needed once the server holds one.
//
// A line is the line in the source as ADT serves it — the same numbering vsp's
// read tools show — so the old method-relative 'method' parameter is gone; name
// the object and give the line you can see.

func (s *Server) handleSetBreakpoint(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}

	args := request.GetArguments()
	kind, _ := args["kind"].(string)
	if kind == "" {
		kind = "line"
	}

	var bp adt.Breakpoint
	switch kind {
	case "line":
		program, _ := args["program"].(string)
		if program == "" {
			return newToolResultError("program is required for line breakpoints"), nil
		}
		lineFloat, ok := args["line"].(float64)
		if !ok || lineFloat <= 0 {
			return newToolResultError("line is required and must be positive for line breakpoints"), nil
		}
		uri, err := sess.dbg.ResolveLineURI(ctx, program, mainProgramArg(args))
		if err != nil {
			return newToolResultError(err.Error()), nil
		}
		condition, _ := args["condition"].(string)
		bp = adt.Breakpoint{Kind: adt.BreakpointKindLine, URI: uri, Line: int(lineFloat), Condition: condition}

	case "statement":
		statement, _ := args["statement"].(string)
		if statement == "" {
			return newToolResultError("statement is required for statement breakpoints (e.g., 'CALL FUNCTION', 'SELECT', 'LOOP')"), nil
		}
		bp = adt.Breakpoint{Kind: adt.BreakpointKindStatement, Statement: statement}

	case "exception":
		exception, _ := args["exception"].(string)
		if exception == "" {
			return newToolResultError("exception is required for exception breakpoints (e.g., 'CX_SY_ZERODIVIDE')"), nil
		}
		bp = adt.Breakpoint{Kind: adt.BreakpointKindException, Exception: exception}

	default:
		return newToolResultError(fmt.Sprintf("Invalid breakpoint kind: %s. Valid kinds: line, statement, exception", kind)), nil
	}

	bps, err := sess.dbg.ADTAdd(ctx, bp)
	if err != nil {
		return newToolResultError(fmt.Sprintf("SetBreakpoint failed over %s: %v", sess.route, err)), nil
	}
	// SAP answers per breakpoint: one it cannot place comes back with a reason
	// and no id. Saying "set" then would send the caller off to wait for a stop
	// that cannot come.
	if rejected := sess.dbg.Rejected(); len(rejected) > 0 {
		var reasons []string
		for _, r := range rejected {
			if reason := strings.TrimSpace(r.ErrorMessage); reason != "" {
				reasons = append(reasons, reason)
			}
		}
		if len(reasons) == 0 {
			reasons = []string{"no reason given"}
		}
		return newToolResultError(fmt.Sprintf("SAP refused the breakpoint: %s\n%s",
			strings.Join(reasons, "; "), breakpointCount(len(bps)))), nil
	}

	var msg strings.Builder
	msg.WriteString(breakpointSetLine(bp, args, bps))
	// How to catch anything is news only while nothing is catching: with a
	// listener waiting, a program stopped or a RUN going, it is noise.
	if !sess.catching() && !debugRunInProgress() {
		msg.WriteString("\nBreakpoints only fire for code running in ANOTHER session. Start DebuggerListen, " +
			"then trigger the code from SAP GUI, an HTTP request or a separate RFC call.")
	}
	return mcp.NewToolResultText(msg.String()), nil
}

// breakpointCount is the closing half of a breakpoint answer: how many are
// registered, and where the list is, instead of the list itself.
func breakpointCount(n int) string {
	return fmt.Sprintf("%d registered; GET_BREAKPOINTS lists them.", n)
}

// breakpointSetLine says in one line which breakpoint was set: where, its id,
// and how many the session now has. The new one is the last of the set SAP
// returned, since it was added last.
func breakpointSetLine(bp adt.Breakpoint, args map[string]any, bps []adt.Breakpoint) string {
	var placed adt.Breakpoint
	if len(bps) > 0 {
		placed = bps[len(bps)-1]
	}
	var where string
	switch bp.Kind {
	case adt.BreakpointKindStatement:
		where = "on statement " + bp.Statement
	case adt.BreakpointKindException:
		where = "on exception " + bp.Exception
	default:
		program, _ := args["program"].(string)
		line := bp.Line
		where = fmt.Sprintf("at %s line %d", strings.ToUpper(strings.TrimSpace(program)), line)
		if placed.ActualLine > 0 && placed.ActualLine != line {
			where = fmt.Sprintf("at %s line %d (asked for %d)", strings.ToUpper(strings.TrimSpace(program)), placed.ActualLine, line)
		}
	}
	id := ""
	if placed.ID != "" {
		id = " (id " + placed.ID + ")"
	}
	return fmt.Sprintf("Breakpoint set %s%s. %s", where, id, breakpointCount(len(bps)))
}

// mainProgramArg is the program an include runs in, when the caller names it:
// main_program, or context as ADT itself calls it.
func mainProgramArg(args map[string]any) string {
	for _, key := range []string{"main_program", "context"} {
		if v, _ := args[key].(string); strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s *Server) handleGetBreakpoints(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	bps, err := sess.dbg.ADTBreakpoints(ctx)
	if err != nil {
		return newToolResultError(fmt.Sprintf("GetBreakpoints failed: %v", err)), nil
	}
	// SAP answers the breakpoint GET with an empty body, so this is the set this
	// server registered, not everything the user has anywhere. Saying so is the
	// difference between a useful answer and a misleading one.
	return mcp.NewToolResultText(saprfc.FormatBreakpoints(bps) +
		"\n(The set this session registered. ADT does not report breakpoints made by other clients.)"), nil
}

func (s *Server) handleDeleteBreakpoint(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	bpID, _ := request.GetArguments()["breakpoint_id"].(string)
	if bpID == "" {
		return newToolResultError("breakpoint_id is required (or 'all')"), nil
	}
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	if strings.EqualFold(bpID, "all") {
		if err := sess.dbg.ADTClearBreakpoints(ctx); err != nil {
			return newToolResultError(fmt.Sprintf("DeleteBreakpoint failed: %v", err)), nil
		}
		return mcp.NewToolResultText("All breakpoints registered by this session were removed."), nil
	}
	bps, err := sess.dbg.ADTDropBreakpoint(ctx, bpID)
	if err != nil {
		return newToolResultError(fmt.Sprintf("DeleteBreakpoint failed: %v", err)), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("Breakpoint %s removed. %d registered.", bpID, len(bps))), nil
}

func (s *Server) handleCallRFC(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	// A function module does whatever it is written to do, so this is gated
	// like rfc call and RunReport: a workflow operation, refused under
	// --read-only before the WebSocket connects.
	if err := s.adtClient.Safety().CheckOperation(adt.OpWorkflow, "CallRFC"); err != nil {
		return newToolResultError(err.Error()), nil
	}

	function, ok := request.GetArguments()["function"].(string)
	if !ok || function == "" {
		return newToolResultError("function is required"), nil
	}

	// params: a JSON string or an object. A string value goes to an
	// elementary parameter; an object or array to a structure or table.
	params := make(map[string]any)
	switch raw := request.GetArguments()["params"].(type) {
	case string:
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &params); err != nil {
				return newToolResultError(fmt.Sprintf("Invalid params JSON: %v", err)), nil
			}
		}
	case map[string]any:
		params = raw
	}
	for k, v := range params {
		switch v.(type) {
		case string, map[string]any, []any, nil:
		default:
			params[k] = fmt.Sprintf("%v", v)
		}
	}

	// Ensure WebSocket client is connected
	if err := s.ensureDebugWSClient(ctx); err != nil {
		return newToolResultError(fmt.Sprintf("Failed to connect to ZADT_VSP WebSocket: %v. Ensure ZADT_VSP is deployed and SAPC/SICF are configured.", err)), nil
	}

	result, err := s.debugWSClient.CallRFC(ctx, function, params)
	if err != nil {
		return newToolResultError(fmt.Sprintf("CallRFC failed: %v", err)), nil
	}

	// Format result
	resultJSON, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(fmt.Sprintf("RFC call completed.\n\nFunction: %s\nSubrc: %d\n\nResult:\n%s", function, result.Subrc, string(resultJSON))), nil
}
