// Package mcp provides the MCP server implementation for ABAP ADT tools.
// handlers_debugger_legacy.go drives the ABAP debugger through SAP's own ADT
// resources on the session the server holds (handlers_debug_session.go).
//
// It used to drive them through the stateless ADT client, which is why these
// tools shipped disabled: listen and attach each got their own session, so the
// attach never found the debuggee the listen had caught. Nothing about the
// resources was wrong — only the session under them.
package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/acradibotC/sap-connect-agent/pkg/saprfc"
)

// routeDebuggerLegacyAction routes "debug" sub-actions for the session debugger.
func (s *Server) routeDebuggerLegacyAction(ctx context.Context, action, objectType, objectName string, params map[string]any) (*mcp.CallToolResult, bool, error) {
	if action != "debug" {
		return nil, false, nil
	}
	switch objectType {
	case "LISTEN":
		return s.callHandler(ctx, s.handleDebuggerListen, params)
	case "RUN":
		return s.callHandler(ctx, s.handleDebuggerRun, params)
	case "RUN_RESULT":
		return s.callHandler(ctx, s.handleDebuggerRunResult, params)
	case "ATTACH":
		return s.callHandler(ctx, s.handleDebuggerAttach, params)
	case "DETACH":
		return s.callHandler(ctx, s.handleDebuggerDetach, params)
	case "STEP":
		return s.callHandler(ctx, s.handleDebuggerStep, params)
	case "GET_STACK":
		return s.callHandler(ctx, s.handleDebuggerGetStack, params)
	case "GET_VARIABLES":
		return s.callHandler(ctx, s.handleDebuggerGetVariables, params)
	}
	return nil, false, nil
}

// handleDebuggerListen waits for a debuggee and attaches to it in one call.
//
// Listen and attach are one tool rather than two because the debuggee is only
// attachable while it waits: a caller that reads an id out of one result and
// passes it to the next call loses that race often enough to be useless.
// DebuggerAttach remains for the case where a caller has an id already.
func (s *Server) handleDebuggerListen(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	user, _ := request.GetArguments()["user"].(string)
	if user == "" {
		user = sess.user
	}
	timeout := 60
	if t, ok := request.GetArguments()["timeout"].(float64); ok && t > 0 {
		timeout = int(t)
		if timeout > 240 {
			timeout = 240
		}
	}

	sess.beginCatch()
	who, _, err := sess.dbg.ADTCatch(ctx, user, saprfc.IDEID, saprfc.TerminalID, timeout)
	sess.endCatch(err == nil && who != nil)
	if err != nil {
		return newToolResultError(fmt.Sprintf("DebuggerListen failed over %s: %v", sess.route, err)), nil
	}
	if who == nil {
		return mcp.NewToolResultText(fmt.Sprintf(
			"No debuggee stopped within %ds. Breakpoints only fire for code running in another session — "+
				"trigger the code from SAP GUI, an HTTP request or a separate RFC call while this listener waits.", timeout)), nil
	}

	info, err := sess.dbg.StackInfo(ctx)
	if err != nil {
		return newToolResultError(fmt.Sprintf("attached to %s but could not read the stack: %v", who.ID, err)), nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Attached to %s (%s) over %s.\n\n", who.ID, who.User, sess.route)
	fmt.Fprintf(&sb, "Stopped in %s at %s\n\n", stopWhat(who.Type, who.Name), saprfc.FramePlace(who.Program, who.Include, who.Line))
	sess.setLastStack(info)
	sb.WriteString(saprfc.FormatStack(info))
	sb.WriteString("\nDebuggerGetVariables reads the locals; DebuggerStep moves; DebuggerDetach releases the debuggee.")
	return mcp.NewToolResultText(sb.String()), nil
}

func (s *Server) handleDebuggerAttach(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	debuggeeID, ok := request.GetArguments()["debuggee_id"].(string)
	if !ok || debuggeeID == "" {
		return newToolResultError("debuggee_id is required"), nil
	}
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	user, _ := request.GetArguments()["user"].(string)
	if user == "" {
		user = sess.user
	}

	sess.setLastStack(nil)
	if _, err := sess.dbg.ADTAttach(ctx, debuggeeID, user); err != nil {
		return newToolResultError(fmt.Sprintf("DebuggerAttach failed: %v", err)), nil
	}
	sess.setAttached(true)
	info, err := sess.dbg.StackInfo(ctx)
	if err != nil {
		return newToolResultError(fmt.Sprintf("attached but could not read the stack: %v", err)), nil
	}
	sess.setLastStack(info)
	return mcp.NewToolResultText("Attached to " + debuggeeID + ".\n\n" + saprfc.FormatStack(info)), nil
}

func (s *Server) handleDebuggerDetach(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	s.debugMu.Lock()
	open := s.debugSess != nil
	var run chan debugRunOutcome
	if open {
		run = s.debugSess.run
	}
	s.debugMu.Unlock()
	if !open {
		return mcp.NewToolResultText("No debug session is open."), nil
	}
	if err := s.closeDebugSession(ctx); err != nil {
		return mcp.NewToolResultText("The debug session closed, but SAP did not confirm the program was released: " + err.Error() + debugRunEnd(run)), nil
	}
	return mcp.NewToolResultText("Debuggee released and the debug session closed." + debugRunEnd(run)), nil
}

func (s *Server) handleDebuggerStep(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	stepType, _ := request.GetArguments()["step_type"].(string)
	switch stepType {
	case "stepInto", "stepOver", "stepReturn", "stepContinue", "stepRunToLine", "stepJumpToLine", "terminateDebuggee":
	case "":
		return newToolResultError("step_type is required"), nil
	default:
		return newToolResultError(fmt.Sprintf("Invalid step_type: %s. Valid values: stepInto, stepOver, stepReturn, stepContinue, stepRunToLine, stepJumpToLine", stepType)), nil
	}

	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	// Run-to and jump-to name their line: the object (an include with the
	// program it runs in) and the line, as SET_BREAKPOINT takes them.
	target := ""
	if stepType == "stepRunToLine" || stepType == "stepJumpToLine" {
		args := request.GetArguments()
		program, _ := args["program"].(string)
		line, _ := args["line"].(float64)
		if strings.TrimSpace(program) == "" || line <= 0 {
			return newToolResultError(stepType + " needs program (the object the line is in; an include takes main_program too) and line"), nil
		}
		uri, err := sess.dbg.ResolveLineURI(ctx, program, mainProgramArg(args))
		if err != nil {
			return newToolResultError(err.Error()), nil
		}
		target = fmt.Sprintf("%s#start=%d", uri, int(line))
	}
	if _, err := sess.dbg.ADTStepTo(ctx, stepType, target); err != nil {
		if stepType == "terminateDebuggee" && saprfc.DebuggeeEnded(err) {
			sess.setAttached(false)
			sess.setLastStack(nil)
			return mcp.NewToolResultText("terminateDebuggee executed: the program was ended in the debugger, without a dump. " +
				"DETACH closes the debug session."), nil
		}
		if saprfc.DebuggeeEnded(err) {
			// A step out of the last block, or a continue with no breakpoint
			// ahead: the program ran to its end. That is news, not a failure.
			sess.setAttached(false)
			sess.setLastStack(nil)
			return mcp.NewToolResultText(stepType + " executed: the program ran to its end and is no longer in the debugger. " +
				"DETACH closes the debug session" + runResultHint() + "."), nil
		}
		return newToolResultError(fmt.Sprintf("DebuggerStep failed: %v", err)), nil
	}
	// Where it landed is the only part of a step worth reporting.
	info, err := sess.dbg.StackInfo(ctx)
	if err != nil {
		sess.setLastStack(nil)
		return mcp.NewToolResultText(stepType + " executed; the stack could not be read: " + err.Error()), nil
	}
	// Only the frames above the part of the stack the step did not touch: a
	// step within one routine is one line of news, a call or a return a line
	// or two, not the whole stack again.
	stack, move := sess.stepStack(info)
	head := stepType + " executed."
	if move != "" {
		head = stepType + " executed (" + move + ")."
	}
	return mcp.NewToolResultText(head + "\n\n" + stack), nil
}

func (s *Server) handleDebuggerGetStack(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	info, err := sess.dbg.StackInfo(ctx)
	if err != nil {
		return newToolResultError(fmt.Sprintf("DebuggerGetStack failed: %v", err)), nil
	}
	sess.setLastStack(info)
	return mcp.NewToolResultText(saprfc.FormatStack(info)), nil
}

// handleDebuggerGetVariables reads the stopped frame's own variables by default,
// and named ones when asked. The walk from @ROOT to the locals is done here
// rather than left to the caller: the ids that address the tree are handed out
// by the level above, so "read the variables" is two calls, not one, and a
// caller should not have to know that.
func (s *Server) handleDebuggerGetVariables(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}

	// variable_ids, or names as a caller naturally says it; a list or one
	// name. Ignoring an unknown key used to answer every local instead of
	// what was asked, which looks like an answer and is not one.
	var ids []string
	args := request.GetArguments()
	for _, key := range []string{"variable_ids", "names", "name"} {
		switch raw := args[key].(type) {
		case []interface{}:
			for _, v := range raw {
				if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
					ids = append(ids, strings.TrimSpace(str))
				}
			}
		case string:
			for _, str := range strings.Split(raw, ",") {
				if strings.TrimSpace(str) != "" {
					ids = append(ids, strings.TrimSpace(str))
				}
			}
		}
		if len(ids) > 0 {
			break
		}
	}

	if len(ids) == 0 || (len(ids) == 1 && strings.EqualFold(ids[0], "@ROOT")) {
		fv, err := sess.dbg.FrameVars(ctx)
		if err != nil {
			return newToolResultError(fmt.Sprintf("DebuggerGetVariables failed: %v", err)), nil
		}
		// The heading says what the list is: a frame without locals of its own
		// shows its parameters and the program's globals, and says so. The
		// program comes from the stack printed last; no request is spent on it.
		return mcp.NewToolResultText(saprfc.FormatFrameVariables(fv, sess.lastFrameProgram())), nil
	}

	// One composite id expands to its components; anything else is read by name.
	if len(ids) == 1 && strings.HasPrefix(ids[0], "@") {
		info, err := sess.dbg.Expand(ctx, ids[0])
		if err != nil {
			return newToolResultError(fmt.Sprintf("DebuggerGetVariables failed: %v", err)), nil
		}
		if info == nil {
			return mcp.NewToolResultText("Nothing under " + ids[0] + "."), nil
		}
		return mcp.NewToolResultText(saprfc.FormatVariables(info.Variables)), nil
	}

	vars, err := sess.dbg.Vars(ctx, ids)
	if err != nil {
		return newToolResultError(fmt.Sprintf("DebuggerGetVariables failed: %v", err)), nil
	}
	// A structure named — or one line of a table of them — is listed with its
	// components, one level deep: "{…}" alone answered nothing that was asked.
	comps := sess.dbg.ExpandStructures(ctx, vars)
	return mcp.NewToolResultText(saprfc.FormatNamedVariablesExpanded(ids, vars, comps)), nil
}
