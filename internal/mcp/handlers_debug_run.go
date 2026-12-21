package mcp

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/saprfc"
)

// RUN is the whole catch in one call: an optional breakpoint, a listener, and
// the program started on a connection of its own while the listener waits.
// Before it a caller had to start the program from somewhere else at the
// right moment (a second agent, a person in SAP GUI), since LISTEN blocks.
//
// What starts the program:
//   - report: ADT's own program run (POST /programs/programrun/<report>,
//     SUBMIT … AND RETURN), nothing created on the system;
//   - abap: code run as execute_abap runs it, for what is not a report: a
//     function module (a Smart Form's), CALL TRANSACTION for a transaction's
//     start, a method;
//   - smartform: a Smart Form with sample data, whose PDF is written when it
//     ends (handlers_debug_smartform.go).
//
// All run in an HTTP session, which is what an external breakpoint for the
// user catches; neither has SAP GUI, so a screen the program would draw fails
// there, after the stop.

// debugRunLead is how long the listener gets to register before the program
// starts: a program that reaches the breakpoint before SAP knows of the
// listener runs past it.
var debugRunLead = 3 * time.Second

// debugRunCleanupDelay is the wait before a second try at removing a
// temporary program the run's own cleanup could not remove.
var debugRunCleanupDelay = 5 * time.Second

// lastDebugRun is the last program RUN started and how it ended, kept for
// RUN_RESULT: DETACH waits only a little for it.
var lastDebugRun struct {
	sync.Mutex
	what    string
	ended   bool
	outcome debugRunOutcome
	at      time.Time
}

func (s *Server) setLastDebugRun(what string, o debugRunOutcome) {
	lastDebugRun.Lock()
	defer lastDebugRun.Unlock()
	lastDebugRun.what, lastDebugRun.ended, lastDebugRun.outcome, lastDebugRun.at = what, true, o, time.Now()
}

func (s *Server) handleDebuggerRunResult(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	lastDebugRun.Lock()
	defer lastDebugRun.Unlock()
	switch {
	case lastDebugRun.what == "":
		return mcp.NewToolResultText("RUN has started nothing yet."), nil
	case !lastDebugRun.ended:
		return mcp.NewToolResultText("The program RUN started (" + lastDebugRun.what + ") is still running."), nil
	}
	return mcp.NewToolResultText(fmt.Sprintf("The program RUN started (%s), at %s: %s", lastDebugRun.what, lastDebugRun.at.Format("15:04:05"), lastDebugRun.outcome.text(runResultMaxChars))), nil
}

// debugRunInProgress reports whether the program the last RUN started has not
// ended yet.
func debugRunInProgress() bool {
	lastDebugRun.Lock()
	defer lastDebugRun.Unlock()
	return lastDebugRun.what != "" && !lastDebugRun.ended
}

// debugRunBudget caps how long a started program may run, a stop in the
// debugger included; the request that started it waits that long at most.
const debugRunBudget = 30 * time.Minute

type debugRunOutcome struct {
	output string
	err    error
}

// How much of a run's output each answer carries. RUN_RESULT is where the
// whole of it is asked for; DETACH says how the run ended and shows the head.
const (
	runOutcomeMaxChars   = 2000
	runResultMaxChars    = 8000
	detachOutputMaxLines = 10
)

func (o debugRunOutcome) String() string { return o.text(runOutcomeMaxChars) }

// text is the end status and the output, cut at max characters.
func (o debugRunOutcome) text(max int) string {
	if o.err != nil {
		return "it failed: " + runErrorText(o.err)
	}
	out := o.outputText(max)
	if out == "" {
		return "it finished, with no output"
	}
	return "it finished" + out
}

// outputText is ". Output:" and the output, cut at max characters; empty
// when there is none.
func (o debugRunOutcome) outputText(max int) string {
	out := strings.TrimSpace(o.output)
	if out == "" {
		return ""
	}
	if len(out) > max {
		// Cut at a line end, and say how much is left out.
		cut := out[:max]
		if i := strings.LastIndex(cut, "\n"); i > max/2 {
			cut = cut[:i]
		}
		return fmt.Sprintf(". Output (the first %d of %d characters; the rest is cut):\n%s\n…(cut)", len(cut), len(out), cut)
	}
	return ". Output:\n" + out
}

// runErrorMaxChars caps SAP's message in a failed run's answer.
const runErrorMaxChars = 300

// runErrorText is why a run failed, as SAP said it: an ADT exception document
// shortened to its sentence, an HTML error page (a program that ends in a
// MESSAGE … TYPE 'E' or a dump answers 500 with one, logo and all) to its
// text. A failure only the abap wrapper causes gets its hint.
func runErrorText(err error) string {
	msg := saprfc.CompactADTError(err).Error()
	if page := htmlStart(msg); page >= 0 {
		text := sapPageText(msg[page:])
		var apiErr *adt.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode > 0 && !strings.HasPrefix(text, strconv.Itoa(apiErr.StatusCode)) {
			text = fmt.Sprintf("HTTP %d: %s", apiErr.StatusCode, text)
		}
		msg = text
	}
	if len(msg) > runErrorMaxChars {
		cut := msg[:runErrorMaxChars]
		// Not in the middle of a UTF-8 character.
		for len(cut) > 0 && !utf8.ValidString(cut) {
			cut = cut[:len(cut)-1]
		}
		msg = strings.TrimSpace(cut) + "…"
	}
	return msg + listOutputHint(msg)
}

// htmlStart is where an HTML page starts in s, or -1.
func htmlStart(s string) int {
	lower := strings.ToLower(s)
	first := -1
	for _, tag := range []string{"<!doctype html", "<html"} {
		if i := strings.Index(lower, tag); i >= 0 && (first < 0 || i < first) {
			first = i
		}
	}
	return first
}

var (
	htmlTitle   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	htmlDropped = regexp.MustCompile(`(?is)<head\b.*?</head>|<style\b.*?</style>|<script\b.*?</script>|<!--.*?-->`)
	htmlTag     = regexp.MustCompile(`(?s)<[^>]*>`)
	sapPageFoot = regexp.MustCompile(`(?i)server time:|©`)
)

// sapPageText is the text of an SAP error page: what its body says, tags,
// styles and the inline logo dropped, whitespace collapsed, the footer (server
// time, copyright) cut off. The title stands in for an empty body.
func sapPageText(page string) string {
	title := ""
	if m := htmlTitle.FindStringSubmatch(page); m != nil {
		title = collapseSpace(html.UnescapeString(htmlTag.ReplaceAllString(m[1], " ")))
	}
	body := htmlDropped.ReplaceAllString(page, " ")
	body = collapseSpace(html.UnescapeString(htmlTag.ReplaceAllString(body, " ")))
	if loc := sapPageFoot.FindStringIndex(body); loc != nil && loc[0] > 0 {
		body = strings.TrimSpace(body[:loc[0]])
	}
	if body == "" {
		return title
	}
	return body
}

func collapseSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// listOutputHint explains SAP's "Use of ABAP List features" failure: abap
// code runs as execute_abap runs it, inside an ABAP Unit test method, where
// there is no list to WRITE to.
func listOutputHint(msg string) string {
	if !strings.Contains(strings.ToLower(msg), "list features") {
		return ""
	}
	return "\nThe abap code runs inside an ABAP Unit test method, where list output (WRITE, ULINE, SKIP …) is not allowed. " +
		"Only a value handed back comes out: assign it to lv_result, or call return_value( … ). " +
		"To debug code that writes a list, put it in a report and RUN it with report=, whose list output is returned."
}

// runResultHint points at RUN_RESULT when a program RUN started is what the
// debug session holds.
func runResultHint() string {
	lastDebugRun.Lock()
	defer lastDebugRun.Unlock()
	if lastDebugRun.what == "" {
		return ""
	}
	return "; RUN_RESULT shows the program's output"
}

// head is the end status and the first lines of the output, with a count of
// the rest and where to read them.
func (o debugRunOutcome) head(lines int) string {
	if o.err != nil {
		return "it failed: " + runErrorText(o.err)
	}
	out := strings.TrimSpace(strings.ReplaceAll(o.output, "\r\n", "\n"))
	if out == "" {
		return "it finished, with no output"
	}
	all := strings.Split(out, "\n")
	if len(all) <= lines {
		return "it finished. Output:\n" + out
	}
	return fmt.Sprintf("it finished. Output:\n%s\n(… %d more lines; RUN_RESULT shows all)",
		strings.Join(all[:lines], "\n"), len(all)-lines)
}

// systemProgramHint names the one reason a RUN ends without a stop that
// nothing in the answer shows: SAP does not stop in a system program (TRDIR
// status S). Said, not checked: checking would cost a request to SAP.
func systemProgramHint(program string) string {
	program = strings.ToUpper(strings.TrimSpace(program))
	if program == "" {
		return ""
	}
	return fmt.Sprintf("\nIf %s is a system program (TRDIR status S), the debugger does not stop in it.", program)
}

func (s *Server) handleDebuggerRun(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	report, _ := args["report"].(string)
	code, _ := args["abap"].(string)
	report, code = strings.TrimSpace(report), strings.TrimSpace(code)
	form := strings.ToUpper(getStringParam(args, "smartform"))
	given := 0
	for _, v := range []string{report, code, form} {
		if v != "" {
			given++
		}
	}
	if given != 1 {
		return newToolResultError("RUN needs one of: report (a program to run, as ADT runs it), abap (code that calls what to debug, as execute_abap runs it) or smartform (a form, with data_file)"), nil
	}
	// Running code is gated like ExecuteABAP and RunReport, before anything
	// is set or started.
	if err := s.adtClient.Safety().CheckOperation(adt.OpWorkflow, "DebuggerRun"); err != nil {
		return newToolResultError(err.Error()), nil
	}

	var note strings.Builder
	var formRun *debugSmartForm
	if form != "" {
		var err error
		if formRun, err = s.prepareSmartFormDebug(ctx, form, args); err != nil {
			return newToolResultError(err.Error()), nil
		}
		note.WriteString(formRun.note)
	}
	started := startedWhat(report)
	if formRun != nil {
		started = "Smart Form " + form
	}
	program, _ := args["program"].(string)
	// The program a no-stop answer names: the report run, else the one the
	// breakpoint is in.
	hintProgram := report
	if hintProgram == "" {
		hintProgram = program
	}

	sess, err := s.debugger(ctx)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	// ownBreakpoint is the id of the breakpoint this RUN set itself, removed
	// again when the run ends without a stop: left behind, it made the next
	// RUN at the same line fail as "already existing".
	var ownBreakpoint string
	if strings.TrimSpace(program) != "" {
		before := len(sess.dbg.RegisteredBreakpoints())
		res, err := s.handleSetBreakpoint(ctx, request)
		switch {
		case err != nil || res == nil:
			return res, err
		case res.IsError && breakpointAlreadyThere(sess.dbg.Rejected()):
			// Set before, by SET_BREAKPOINT or an earlier RUN: it stops this
			// run as well, and stays.
			fmt.Fprintf(&note, "Breakpoint at %s line %v was already set; RUN uses it.\n", strings.ToUpper(strings.TrimSpace(program)), args["line"])
		case res.IsError:
			return res, nil
		default:
			// SAP answers the whole set; the one added last is this RUN's.
			if after := sess.dbg.RegisteredBreakpoints(); len(after) > before {
				ownBreakpoint = after[len(after)-1].ID
			}
			fmt.Fprintf(&note, "Breakpoint set at %s line %v.\n", program, args["line"])
		}
	}
	// noStop is the answer for a run that ended without stopping: how it
	// ended, and the breakpoint this RUN set taken down again. The listener
	// must have ended first, since it holds the session's connection.
	noStop := func(o debugRunOutcome) string {
		msg := o.noStopText(hintProgram, strings.TrimSpace(program) != "")
		if ownBreakpoint != "" {
			if _, err := sess.dbg.ADTDropBreakpoints(ctx, []string{ownBreakpoint}); err != nil {
				msg += "\nThe breakpoint this RUN set could not be removed (" + runErrorText(err) + "); DELETE_BREAKPOINT removes it."
			} else {
				msg += "\nThe breakpoint this RUN set is removed again."
			}
		}
		return msg
	}
	timeout := 60
	if t, ok := args["timeout"].(float64); ok && t > 0 {
		timeout = min(int(t), 240)
	}

	type caught struct {
		who *saprfc.ADTDebuggee
		err error
	}
	catch := make(chan caught, 1)
	sess.beginCatch()
	go func() {
		who, _, err := sess.dbg.ADTCatch(ctx, sess.user, saprfc.IDEID, saprfc.TerminalID, timeout)
		sess.endCatch(err == nil && who != nil)
		catch <- caught{who, err}
	}()
	select {
	case c := <-catch: // the listener failed before the program could start
		if c.err != nil {
			return newToolResultError(fmt.Sprintf("DebuggerRun: the listener failed over %s: %v", sess.route, c.err)), nil
		}
		return newToolResultError("DebuggerRun: the listener ended before the program started"), nil
	case <-time.After(debugRunLead):
	}

	// The program outlives this call when it stops: it waits in the debugger
	// until DETACH, so it runs on a context of its own.
	run := make(chan debugRunOutcome, 1)
	sess.run = run
	lastDebugRun.Lock()
	lastDebugRun.what, lastDebugRun.ended = started, false
	lastDebugRun.Unlock()
	go func() {
		runCtx, cancel := context.WithTimeout(context.Background(), debugRunBudget)
		defer cancel()
		runCtx = adt.WithCallDeadline(runCtx)
		var o debugRunOutcome
		if formRun != nil {
			o = s.runSmartFormDebug(runCtx, formRun)
		} else if report != "" {
			o.output, o.err = s.adtClient.RunProgram(runCtx, report)
		} else {
			res, err := s.adtClient.ExecuteABAP(runCtx, code, nil)
			o.err = err
			if res != nil {
				o.output = strings.Join(res.Output, "\n")
				if err == nil && !res.Success && res.Message != "" {
					o.err = fmt.Errorf("%s", res.Message)
				}
				// The run's own cleanup cannot delete a program that is still
				// running, as one stopped in the debugger is when its request
				// ends. Once more, after a moment, so nothing stays in $TMP.
				if !res.CleanedUp && res.ProgramName != "" {
					time.Sleep(debugRunCleanupDelay)
					cctx, ccancel := context.WithTimeout(context.Background(), time.Minute)
					warnings := s.adtClient.RemoveTemporaryProgram(cctx, res.ProgramName)
					ccancel()
					if len(warnings) > 0 {
						o.output += "\nCleanup: " + strings.Join(warnings, "; ")
					} else {
						o.output += "\nCleanup: " + res.ProgramName + " removed on a second try."
					}
				}
			}
		}
		s.setLastDebugRun(started, o)
		run <- o
	}()

	select {
	case c := <-catch:
		if c.err != nil {
			return newToolResultError(fmt.Sprintf("DebuggerRun: listening failed over %s: %v", sess.route, c.err)), nil
		}
		if c.who == nil {
			msg := fmt.Sprintf("%sNothing stopped within %ds.", note.String(), timeout)
			select {
			case o := <-run:
				msg += " " + noStop(o)
			case <-time.After(5 * time.Second):
				msg += " The program is still running; DETACH reports how it ends."
			}
			return mcp.NewToolResultText(msg), nil
		}
		info, err := sess.dbg.StackInfo(ctx)
		if err != nil {
			return newToolResultError(fmt.Sprintf("attached to %s but could not read the stack: %v", c.who.ID, err)), nil
		}
		var sb strings.Builder
		sb.WriteString(note.String())
		fmt.Fprintf(&sb, "Started %s; attached to %s (%s) over %s.\n\n", started, c.who.ID, c.who.User, sess.route)
		fmt.Fprintf(&sb, "Stopped in %s at %s\n\n", stopWhat(c.who.Type, c.who.Name), stopPlace(c.who.Program, c.who.Include, c.who.Line))
		sess.setLastStack(info)
		sb.WriteString(saprfc.FormatStack(info))
		if formRun == nil && strings.Contains(strings.ToUpper(c.who.Program), smartFormPoolPrefix) {
			sb.WriteString("\nThis is the generated code of a Smart Form. RUN with smartform=<form> and data_file debugs it and writes the PDF of the same run as well.")
		}
		sb.WriteString("\nThe program waits in the debugger. GET_VARIABLES reads, STEP moves; DETACH lets it finish and reports how it ended.")
		return mcp.NewToolResultText(sb.String()), nil

	case o := <-run:
		// It ended before anything stopped: no breakpoint on its way, or the
		// listener was not yet registered. The listener is taken down from a
		// connection of its own, since this one is blocked in it.
		if t, terr := s.statefulADTTransport(); terr == nil {
			_ = sess.dbg.ADTStopListenerVia(ctx, t)
		}
		select {
		case <-catch:
		case <-time.After(5 * time.Second):
			// The listener still holds the session's connection: the
			// breakpoint is left as it is rather than queued behind it.
			ownBreakpoint = ""
		}
		return mcp.NewToolResultText(note.String() + noStop(o)), nil
	}
}

// breakpointAlreadyThere reports whether SAP refused a breakpoint only because
// the same one is registered already.
func breakpointAlreadyThere(rejected []adt.Breakpoint) bool {
	if len(rejected) == 0 {
		return false
	}
	for _, r := range rejected {
		if !strings.Contains(strings.ToLower(r.ErrorMessage), "already exist") {
			return false
		}
	}
	return true
}

// noStopText says how a run that never stopped ended: it failed before it
// got to the breakpoint, or it finished without passing one. Only a finished
// run can have run past a breakpoint in a system program, so only it carries
// that hint.
func (o debugRunOutcome) noStopText(hintProgram string, ownBreakpoint bool) string {
	where := "a breakpoint"
	if ownBreakpoint {
		where = "the breakpoint"
	}
	if o.err != nil {
		return "The program failed before reaching " + where + ": " + runErrorText(o.err)
	}
	out := o.outputText(runOutcomeMaxChars)
	if out == "" {
		out = ", with no output."
	}
	return "The program finished without reaching " + where + out + systemProgramHint(hintProgram)
}

func startedWhat(report string) string {
	if report != "" {
		return "report " + strings.ToUpper(report)
	}
	return "the code"
}

// debugRunEnd reports how a program RUN started has ended, waiting for it a
// little: DETACH has just let it go on.
func debugRunEnd(run chan debugRunOutcome) string {
	if run == nil {
		return ""
	}
	select {
	case o := <-run:
		return "\nThe program RUN started: " + o.head(detachOutputMaxLines)
	case <-time.After(20 * time.Second):
		return "\nThe program RUN started is still running; RUN_RESULT reports how it ends."
	}
}

// stopWhat is the kind and name of the place a debuggee stopped, without the
// blanks SAP pads its fixed-length fields with.
func stopWhat(kind, name string) string {
	// The kind field can hold the program as well, padded: "PROG/P ZDEMO      ".
	// A name it already ends with is not repeated.
	words := strings.Fields(kind + " " + name)
	out := words[:0]
	for _, w := range words {
		if len(out) > 0 && strings.EqualFold(out[len(out)-1], w) {
			continue
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// stopPlace is PROGRAM/INCLUDE:LINE, or PROGRAM:LINE when the line is in the
// program's own main source.
func stopPlace(program, include string, line int) string {
	return saprfc.FramePlace(program, include, line)
}
