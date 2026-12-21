// handlers_debug_session.go gives the MCP server a debug session that outlives a
// single tool call.
//
// This is the piece the debugger was missing. Attaching to a debuggee hands back
// a reference that lives in an ABAP roll area, and every later operation hangs
// off it — so a client that opens a connection per call attaches in one and
// finds nothing in the next. That is why the debugger tools shipped disabled and
// why a WebSocket to ZADT_VSP was built to hold the session for them.
//
// An MCP server is a long-lived process, so it can simply hold the session
// itself: one pinned RFC conversation, or one stateful ADT session where there
// is no RFC channel, kept from the first debug call to the detach. No daemon and
// no Z code.
package mcp

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/saprfc"

	openrfc "github.com/oisee/open-rfc-go/rfc"
)

// debugCallTimeout has to outlast a blocking listener, which is a request that
// deliberately does not answer until a debuggee stops.
const debugCallTimeout = 5 * time.Minute

// debugSession is the server's one debugger and whatever carries it.
type debugSession struct {
	dbg *saprfc.Debugger
	// run, set by RUN, answers once the program it started has ended: what
	// it printed, or why it failed. DETACH reports it.
	run chan debugRunOutcome
	// conn is the RFC client whose connection the session pinned, kept so it can
	// be closed with the session. Nil on the HTTPS route.
	conn *openrfc.Client
	// route names the transport in every answer, because the two differ in what
	// they can do — bp_list reads the server's own breakpoint table only over
	// RFC — and a caller that cannot see which one it got cannot know that.
	route string
	user  string
	// http is the session's own ADT transport on the HTTPS route, closed with
	// the session: behind a transport command it owns a helper process. Nil
	// on the RFC route.
	http *adt.Transport

	// state guards what the session remembers between answers.
	state sync.Mutex
	// lastStack is the stack this session last printed, so a STEP can print
	// only what changed. A catch, an attach and GET_STACK set it; a new catch
	// clears it first.
	lastStack *adt.DebugStackInfo
	// listening counts catches in flight (LISTEN, RUN); attached says a
	// debuggee was caught or attached and not released. Together they decide
	// whether a breakpoint answer still needs to say how to catch anything.
	listening int
	attached  bool
}

// setLastStack records the stack the session has just printed in full; nil
// forgets it.
func (d *debugSession) setLastStack(info *adt.DebugStackInfo) {
	d.state.Lock()
	d.lastStack = info
	d.state.Unlock()
}

// stepStack renders the stack after a step against the one printed last, and
// remembers the new one. move is how the step went through the call chain —
// "entered", "returned", or "" — for the answer's first line.
func (d *debugSession) stepStack(info *adt.DebugStackInfo) (text, move string) {
	d.state.Lock()
	prev := d.lastStack
	d.lastStack = info
	d.state.Unlock()
	return saprfc.FormatStackStep(prev, info), saprfc.StackMove(prev, info)
}

// lastFrameProgram is the main program of the frame the debugger's cursor was
// on in the stack printed last, or "" when there is none. It names whose
// globals a variable list shows without asking SAP again.
func (d *debugSession) lastFrameProgram() string {
	d.state.Lock()
	defer d.state.Unlock()
	return saprfc.CursorProgram(d.lastStack)
}

// beginCatch marks a listener in flight and forgets the last stack: what is
// caught next is a new program.
func (d *debugSession) beginCatch() {
	d.state.Lock()
	d.listening++
	d.lastStack = nil
	d.state.Unlock()
}

// endCatch marks the listener done, and the debuggee attached when one was
// caught.
func (d *debugSession) endCatch(caught bool) {
	d.state.Lock()
	d.listening--
	if caught {
		d.attached = true
	}
	d.state.Unlock()
}

func (d *debugSession) setAttached(attached bool) {
	d.state.Lock()
	d.attached = attached
	d.state.Unlock()
}

// catching reports whether something is listening or attached on this session.
func (d *debugSession) catching() bool {
	d.state.Lock()
	defer d.state.Unlock()
	return d.listening > 0 || d.attached
}

// debugger returns the server's debug session, opening one on first use.
//
// RFC is preferred when the system has a gateway: the tunnel carries the same
// ADT resources, and a pinned conversation additionally reaches the ZADT_DEBUG
// facade where it is installed. HTTPS is the fallback and is not a lesser one —
// the conformance test requires both to answer identically.
func (s *Server) debugger(ctx context.Context) (*debugSession, error) {
	s.debugMu.Lock()
	defer s.debugMu.Unlock()
	if s.debugSess != nil {
		return s.debugSess, nil
	}

	user := s.config.Username
	if c, err := s.dialRFC(ctx, nil); err == nil {
		dbg, derr := saprfc.NewDebugger(ctx, c, user)
		if derr == nil {
			s.debugSess = &debugSession{dbg: dbg, conn: c, route: "rfc", user: user}
			return s.debugSess, nil
		}
		_ = c.Close(ctx)
	}

	transport, httpTransport, err := s.statefulADTSession()
	if err != nil {
		return nil, fmt.Errorf("no debug session: neither an RFC channel nor a stateful ADT session could be opened: %w", err)
	}
	s.debugSess = &debugSession{
		dbg:   saprfc.NewADTDebugger(transport, user),
		route: "https",
		user:  user,
		http:  httpTransport,
	}
	return s.debugSess, nil
}

// statefulADTTransport builds the HTTPS session the debugger holds for its whole
// life. It is deliberately not the server's ordinary ADT client: that one is
// stateless by design, and a stateless session is exactly what cannot hold a
// debuggee.
func (s *Server) statefulADTTransport() (saprfc.ADTTransport, error) {
	t, _, err := s.statefulADTSession()
	return t, err
}

// statefulADTSession is statefulADTTransport plus the adt.Transport under it,
// which the session closes when it ends.
func (s *Server) statefulADTSession() (saprfc.ADTTransport, *adt.Transport, error) {
	if s.config.BaseURL == "" {
		return nil, nil, fmt.Errorf("no system URL configured")
	}
	opts := []adt.Option{
		adt.WithClient(s.config.Client),
		adt.WithLanguage(s.config.Language),
		adt.WithSessionType(adt.SessionStateful),
		// The listener is a request that does not answer until something stops.
		adt.WithTimeout(debugCallTimeout),
	}
	if s.config.InsecureSkipVerify {
		opts = append(opts, adt.WithInsecureSkipVerify())
	}
	// The debug session is its own connection; it carries the server's pin.
	if s.adtClient != nil {
		if pin, _, _ := s.adtClient.IdentityStatus(); pin != nil {
			opts = append(opts, adt.WithExpect(*pin))
		}
	}
	// A transport command is a connection of its own too: the debug session
	// gets its own helper process, and so its own session behind it.
	if len(s.config.TransportCmd) > 0 {
		opts = append(opts, adt.WithTransportCmd(s.config.TransportCmd))
	}
	user, password := s.config.Username, s.config.Password
	cookies := s.config.Cookies
	if s.adtClient != nil {
		if cur := s.adtClient.CurrentCookies(); len(cur) > 0 {
			cookies = cur
		}
	}
	if len(cookies) > 0 {
		opts = append(opts, adt.WithCookies(cookies))
		user, password = "", ""
	}
	if s.config.ReauthFunc != nil {
		opts = append(opts, adt.WithReauthFunc(s.config.ReauthFunc))
	}
	// A logon from a password manager (--keepassxc): the same one the server
	// uses, so no second prompt, and no retry of a password SAP refused.
	// Without it this connection sent no logon at all once its borrowed
	// session cookies had expired, and SAP answered "No logon data provided".
	if s.config.CredentialSource != nil {
		gate := s.config.credentialGate
		if gate == nil {
			gate = adt.NewCredentialGate(s.config.CredentialSource)
			gate.OnRefused = s.config.CredentialRefused
			s.config.credentialGate = gate
		}
		opts = append(opts, adt.WithCredentialGate(gate))
	}
	if s.config.ReauthTimeout > 0 {
		opts = append(opts, adt.WithReauthTimeout(s.config.ReauthTimeout))
	}
	cfg := adt.NewConfig(s.config.BaseURL, user, password, opts...)
	t := adt.NewTransport(cfg)
	return saprfc.HTTPSession(t), t, nil
}

// closeDebugSession releases the debuggee, removes the listener registration and
// gives the connection back. Leaving a debuggee attached suspends somebody's
// work process until their call times out, so this runs on detach and on server
// shutdown, not only when a caller remembers.
func (s *Server) closeDebugSession(ctx context.Context) error {
	s.debugMu.Lock()
	sess := s.debugSess
	s.debugSess = nil
	s.debugMu.Unlock()
	if sess == nil {
		return nil
	}
	detachErr := sess.dbg.ADTDetach(ctx)
	_ = sess.dbg.Close(ctx)
	if sess.conn != nil {
		_ = sess.conn.Close(ctx)
	}
	// Last, after the detach above has gone over it: a transport command's
	// helper is told to exit.
	if sess.http != nil {
		_ = sess.http.CloseTransport()
	}
	return detachErr
}
