package hub

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

// Pool starts one child sca-m per system on first use and restarts it when the
// system's entry changes.
type Pool struct {
	Exe   string // the sca-m binary
	Build string

	mu       sync.Mutex
	children map[string]*child
}

type child struct {
	args []string
	c    *client.Client
	done chan struct{}
}

// NewPool serves systems with the sca-m binary at exe.
func NewPool(exe, build string) *Pool {
	return &Pool{Exe: exe, Build: build, children: map[string]*child{}}
}

// Call runs one SAP tool call on the system.
func (p *Pool) Call(ctx context.Context, s System, args map[string]any) (*mcp.CallToolResult, error) {
	if !s.HasADT() {
		return nil, fmt.Errorf("%s has no ADT connection; use SAP GUI (SAP Logon entry %q) for it", s.ID, s.GUILogonEntry)
	}
	c, err := p.get(ctx, s)
	if err != nil {
		return nil, err
	}
	var req mcp.CallToolRequest
	req.Params.Name = "SAP"
	req.Params.Arguments = args
	res, err := c.CallTool(ctx, req)
	if err != nil && ctx.Err() == nil {
		p.drop(s.ID, c)
		return nil, fmt.Errorf("the connection to %s ended (%v); the next call starts it again", s.ID, err)
	}
	return res, err
}

func (p *Pool) get(ctx context.Context, s System) (*client.Client, error) {
	args := s.ChildArgs()
	p.mu.Lock()
	ch := p.children[s.ID]
	if ch != nil {
		select {
		case <-ch.done:
			ch = nil
		default:
			if !slices.Equal(ch.args, args) {
				_ = ch.c.Close()
				ch = nil
			}
		}
	}
	if ch != nil {
		p.mu.Unlock()
		return ch.c, nil
	}
	p.mu.Unlock()

	c, done, err := p.start(ctx, args)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.children[s.ID]; old != nil && slices.Equal(old.args, args) {
		select {
		case <-old.done:
		default:
			_ = c.Close() // another call won the race
			return old.c, nil
		}
	}
	p.children[s.ID] = &child{args: args, c: c, done: done}
	return c, nil
}

func (p *Pool) drop(id string, c *client.Client) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ch := p.children[id]; ch != nil && ch.c == c {
		_ = c.Close()
		delete(p.children, id)
	}
}

// childEnv is the hub's environment without SAP_* variables, so nothing but
// the registry entry decides how a child logs on.
func childEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "SAP_") {
			env = append(env, e)
		}
	}
	return env
}

func (p *Pool) start(ctx context.Context, args []string) (*client.Client, chan struct{}, error) {
	done := make(chan struct{})
	cmdFunc := func(ctx context.Context, command string, env []string, args []string) (*exec.Cmd, error) {
		cmd := exec.Command(command, args...)
		cmd.Env = env
		cmd.Dir = os.TempDir() // a .vsp.json in the project must not change the logon
		return cmd, nil
	}
	c, err := client.NewStdioMCPClientWithOptions(p.Exe, childEnv(), args,
		transport.WithCommandFunc(cmdFunc), transport.WithCommandStderrWriter(&tailWriter{}))
	if err != nil {
		return nil, nil, err
	}
	c.OnConnectionLost(func(error) { closeOnce(done) })
	ictx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "vsp-hub", Version: p.Build}
	if _, err := c.Initialize(ictx, init); err != nil {
		_ = c.Close()
		return nil, nil, fmt.Errorf("starting sca-m for this system: %w", err)
	}
	return c, done, nil
}

func closeOnce(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

// Close stops every child.
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, ch := range p.children {
		_ = ch.c.Close()
		delete(p.children, id)
	}
}

// tailWriter keeps the child's stderr out of the hub's stdout, which carries
// the MCP protocol, and throws it away.
type tailWriter struct{}

func (*tailWriter) Write(b []byte) (int, error) { return len(b), nil }

// Test checks that the system answers and the logon works. It reads one
// standard class name and changes nothing.
func (p *Pool) Test(ctx context.Context, s System) Status {
	st := Status{At: time.Now()}
	if !s.HasADT() {
		st.Message = "no ADT URL: only SAP GUI is configured, nothing to test here"
		return st
	}
	res, err := p.Call(ctx, s, map[string]any{"action": "search", "target": "CL_ABAP_TYPEDESCR", "params": map[string]any{"exact": true}})
	switch {
	case err != nil:
		st.Message = err.Error()
	case res.IsError:
		st.Message = resultText(res)
	default:
		st.OK, st.Message = true, "logged on; ADT answers"
	}
	if len(st.Message) > 400 {
		st.Message = st.Message[:400] + "…"
	}
	return st
}

func resultText(res *mcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if t, ok := c.(mcp.TextContent); ok {
			parts = append(parts, t.Text)
		}
	}
	if len(parts) == 0 {
		return "no answer"
	}
	return strings.Join(parts, "\n")
}

var errNoSystem = errors.New("no such system")
