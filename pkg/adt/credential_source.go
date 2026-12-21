package adt

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// CredentialSource fetches a Basic logon when it is first needed, for example
// from a password manager that asks its user. It is called from inside a
// request and must honour ctx.
type CredentialSource func(ctx context.Context) (user, password string, err error)

// ErrLogonRefused is returned, without contacting SAP, once SAP has answered
// 401 to a logon from a CredentialSource. Sending it again would count against
// login/fails_to_user_lock and could lock the account.
var ErrLogonRefused = errors.New("SAP refused this logon (401); not trying again, to avoid locking the user. Correct the entry in the password manager, then reconnect the MCP server")

// credentialRetryDelay spares the user a second prompt for the follow-up
// requests of one tool call after they declined, or the manager was locked.
const credentialRetryDelay = 10 * time.Second

// WithCredentialSource authenticates with Basic credentials fetched on the
// first request rather than configured up front. No password is kept in Config.
// Each client built this way asks the source on its own; clients that talk to
// the same system as one user should share a CredentialGate instead.
func WithCredentialSource(src CredentialSource) Option {
	return func(c *Config) {
		c.CredentialSource = src
		c.credentialGate = nil
	}
}

// CredentialGate is the logon state of one CredentialSource: the user and
// password once fetched, and whether SAP accepted or refused them. Clients
// given the same gate (WithCredentialGate) ask the source once between them,
// and a refusal seen by any of them stops all of them, so a second connection
// to the system — a debug session, say — neither prompts again nor sends a
// password SAP has already turned down.
type CredentialGate struct {
	source CredentialSource

	// OnRefused, when set, runs once SAP has refused the logon (401): a
	// cache of it is to be dropped, so the next attempt asks the manager.
	OnRefused func()

	mu         sync.Mutex
	user, pass string
	accepted   bool
	refused    bool
	lastErr    error
	lastErrAt  time.Time
}

// NewCredentialGate wraps src for sharing between clients.
func NewCredentialGate(src CredentialSource) *CredentialGate {
	return &CredentialGate{source: src}
}

// WithCredentialGate authenticates like WithCredentialSource, with the logon
// state shared through g.
func WithCredentialGate(g *CredentialGate) Option {
	return func(c *Config) {
		if g == nil {
			return
		}
		c.CredentialSource = g.source
		c.credentialGate = g
	}
}

// lazyBasicAuth adds the Authorization header on the wire. Until SAP has
// accepted the logon once, requests go one at a time, so a wrong password is
// sent exactly once however many calls are waiting.
type lazyBasicAuth struct {
	next http.RoundTripper
	base *url.URL
	gate *CredentialGate
}

func (l *lazyBasicAuth) RoundTrip(req *http.Request) (*http.Response, error) {
	if !keepsSAPCredentials(l.base, req.URL) {
		return l.next.RoundTrip(req)
	}
	g := l.gate
	g.mu.Lock()
	if err := g.ready(req.Context()); err != nil {
		g.mu.Unlock()
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	out := req.Clone(req.Context())
	out.SetBasicAuth(g.user, g.pass)
	first := !g.accepted
	if !first {
		g.mu.Unlock()
	}
	resp, err := l.next.RoundTrip(out)
	if !first {
		g.mu.Lock()
	}
	defer g.mu.Unlock()
	if err != nil {
		return resp, err
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		g.refused, g.accepted = true, false
		g.user, g.pass = "", ""
		if g.OnRefused != nil {
			g.OnRefused()
		}
	case resp.StatusCode < 300:
		g.accepted = !g.refused
	}
	return resp, nil
}

// ready makes sure a logon is at hand; g.mu is held.
func (g *CredentialGate) ready(ctx context.Context) error {
	if g.refused {
		return ErrLogonRefused
	}
	if g.pass != "" {
		return nil
	}
	if g.lastErr != nil && time.Since(g.lastErrAt) < credentialRetryDelay {
		return g.lastErr
	}
	user, pass, err := g.source(ctx)
	if err == nil && (user == "" || pass == "") {
		err = errors.New("the password manager returned an empty user name or password")
	}
	if err != nil {
		g.lastErr, g.lastErrAt = err, time.Now()
		return err
	}
	g.user, g.pass, g.lastErr = user, pass, nil
	return nil
}

// CloseIdleConnections passes http.Client.CloseIdleConnections through.
func (l *lazyBasicAuth) CloseIdleConnections() {
	if c, ok := l.next.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}
