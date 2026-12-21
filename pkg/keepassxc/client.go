// Package keepassxc asks a running KeePassXC for a logon over its browser
// integration protocol (keepassxc-proxy, native messaging framing).
//
// KeePassXC stays in charge: it must be unlocked, the caller must have been
// paired by the user, and the user is asked before an entry is handed out.
// Nothing here opens a .kdbx file or ever sees the master password, and no
// error or log line carries a password.
package keepassxc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/crypto/nacl/box"
)

const maxMessage = 1 << 20

// Errors a caller can act on.
var (
	ErrLocked    = errors.New("KeePassXC is locked: unlock the database and try again")
	ErrDenied    = errors.New("KeePassXC: the request was denied or cancelled")
	ErrNotPaired = errors.New("sca-m is not paired with this KeePassXC database: run `sca-m keepassxc pair`")
	ErrNoEntry   = errors.New("KeePassXC has no entry for this system: the entry's URL must be the SAP URL, in the database that is open")
	ErrOtherUser = errors.New("KeePassXC has an entry for this system, but not for this SAP user: check the entry's user name and password")
	ErrAmbiguous = errors.New("KeePassXC has several matching entries: set the SAP user name, or keep one entry per system")
)

// Association is what pairing leaves behind. Key is a secret of sorts: it
// lets a local program ask, though the user is still prompted for the entry.
type Association struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

// Login is one entry's logon.
type Login struct {
	Username string
	Password string
}

// String keeps the password out of any accidental %v.
func (l Login) String() string { return "login for " + l.Username }

// GoString does the same for %#v.
func (l Login) GoString() string { return l.String() }

// Client is one conversation with KeePassXC.
type Client struct {
	rw       io.ReadWriter
	clientID string
	pub, sec *[32]byte
	server   *[32]byte
	close    func()
}

// ProxyPath finds keepassxc-proxy: KEEPASSXC_PROXY, then the usual install
// folders, then PATH.
func ProxyPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("KEEPASSXC_PROXY")); p != "" {
		return p, nil
	}
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramW6432"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
			p := filepath.Join(base, "KeePassXC", "keepassxc-proxy.exe")
			if st, err := os.Stat(p); base != "" && err == nil && !st.IsDir() {
				return p, nil
			}
		}
	}
	p, err := exec.LookPath("keepassxc-proxy")
	if err != nil {
		return "", errors.New("keepassxc-proxy not found: install KeePassXC, or set KEEPASSXC_PROXY")
	}
	return p, nil
}

// Dial starts keepassxc-proxy and exchanges keys. The process ends with ctx
// or Close, whichever comes first.
func Dial(ctx context.Context) (*Client, error) {
	path, err := ProxyPath()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, path)
	cmd.Stderr = io.Discard
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("starting keepassxc-proxy: %w", err)
	}
	c, err := newClient(struct {
		io.Reader
		io.Writer
	}{out, in})
	stop := func() { _ = in.Close(); cancel(); _ = cmd.Wait() }
	if err != nil {
		timedOut := ctx.Err() != nil
		stop()
		if timedOut {
			return nil, errors.New("KeePassXC did not answer: is it running, with Browser Integration enabled?")
		}
		return nil, err
	}
	c.close = stop
	return c, nil
}

// Close ends the conversation.
func (c *Client) Close() {
	if c.close != nil {
		c.close()
	}
}

func newClient(rw io.ReadWriter) (*Client, error) {
	pub, sec, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	id, err := randomB64(24)
	if err != nil {
		return nil, err
	}
	c := &Client{rw: rw, clientID: id, pub: pub, sec: sec}
	nonce, err := newNonce()
	if err != nil {
		return nil, err
	}
	const action = "change-public-keys"
	if err := c.write(map[string]any{"action": action, "publicKey": b64(pub[:]), "nonce": b64(nonce[:]), "clientID": id}); err != nil {
		return nil, connErr(err)
	}
	r, err := c.read(action)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(r.PublicKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("KeePassXC sent an invalid public key")
	}
	c.server = (*[32]byte)(key)
	return c, nil
}

// Pair asks the user to accept sca-m and returns the association to keep.
func (c *Client) Pair() (Association, error) {
	idKey, _, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return Association{}, err
	}
	key := b64(idKey[:])
	var r struct {
		ID string `json:"id"`
	}
	if err := c.call("associate", map[string]any{"action": "associate", "key": b64(c.pub[:]), "idKey": key}, &r); err != nil {
		return Association{}, err
	}
	if r.ID == "" {
		return Association{}, ErrDenied
	}
	return Association{ID: r.ID, Key: key}, nil
}

// Test checks that the open database knows the association. It reads no entry.
func (c *Client) Test(a Association) error {
	if a.ID == "" || a.Key == "" {
		return ErrNotPaired
	}
	return c.call("test-associate", map[string]any{"action": "test-associate", "id": a.ID, "key": a.Key}, nil)
}

// Login returns the entry for url whose user name is user (case-insensitive),
// or the only entry when user is empty. It never guesses between two.
func (c *Client) Login(a Association, url, user string) (Login, error) {
	if err := c.Test(a); err != nil {
		return Login{}, err
	}
	var r struct {
		Entries []struct {
			Login    string `json:"login"`
			Password string `json:"password"`
		} `json:"entries"`
	}
	msg := map[string]any{"action": "get-logins", "url": url, "keys": []map[string]string{{"id": a.ID, "key": a.Key}}}
	if err := c.call("get-logins", msg, &r); err != nil {
		return Login{}, err
	}
	var found []Login
	for _, e := range r.Entries {
		if e.Password == "" || e.Login == "" || (user != "" && !strings.EqualFold(e.Login, user)) {
			continue
		}
		found = append(found, Login{Username: e.Login, Password: e.Password})
	}
	switch {
	case len(found) == 0 && len(r.Entries) > 0:
		return Login{}, ErrOtherUser
	case len(found) == 0:
		return Login{}, ErrNoEntry
	case len(found) > 1:
		return Login{}, ErrAmbiguous
	}
	return found[0], nil
}

type envelope struct {
	Action    string          `json:"action"`
	Message   string          `json:"message"`
	Nonce     string          `json:"nonce"`
	PublicKey string          `json:"publicKey"`
	Error     string          `json:"error"`
	ErrorCode json.RawMessage `json:"errorCode"`
}

func (c *Client) call(action string, msg map[string]any, into any) error {
	plain, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	nonce, err := newNonce()
	if err != nil {
		return err
	}
	sealed := box.Seal(nil, plain, nonce, c.server, c.sec)
	if err := c.write(map[string]any{"action": action, "message": b64(sealed), "nonce": b64(nonce[:]), "clientID": c.clientID}); err != nil {
		return connErr(err)
	}
	r, err := c.read(action)
	if err != nil {
		return err
	}
	increment(nonce)
	if r.Nonce != b64(nonce[:]) {
		return errors.New("KeePassXC: the answer does not belong to this request")
	}
	raw, err := base64.StdEncoding.DecodeString(r.Message)
	if err != nil {
		return errors.New("KeePassXC sent an unreadable answer")
	}
	open, ok := box.Open(nil, raw, nonce, c.server, c.sec)
	if !ok {
		return errors.New("KeePassXC: the answer could not be decrypted")
	}
	defer clear(open)
	if into == nil {
		return nil
	}
	if json.Unmarshal(open, into) != nil {
		return errors.New("KeePassXC sent an unexpected answer")
	}
	return nil
}

func (c *Client) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	frame := binary.LittleEndian.AppendUint32(make([]byte, 0, len(b)+4), uint32(len(b)))
	_, err = c.rw.Write(append(frame, b...))
	return err
}

// read returns the answer to action. KeePassXC also volunteers messages such
// as database-locked; those are skipped.
func (c *Client) read(action string) (envelope, error) {
	for {
		var n uint32
		if err := binary.Read(c.rw, binary.LittleEndian, &n); err != nil {
			return envelope{}, connErr(err)
		}
		if n == 0 || n > maxMessage {
			return envelope{}, errors.New("KeePassXC sent a message of an unexpected size")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c.rw, b); err != nil {
			return envelope{}, connErr(err)
		}
		var e envelope
		if json.Unmarshal(b, &e) != nil {
			return envelope{}, errors.New("KeePassXC sent an unexpected answer")
		}
		if e.Action != action {
			continue
		}
		if code := strings.Trim(string(e.ErrorCode), `"`); e.Error != "" || (code != "" && code != "null" && code != "0") {
			return envelope{}, protocolError(code, e.Error)
		}
		return e, nil
	}
}

func protocolError(code, text string) error {
	switch code {
	case "1":
		return ErrLocked
	case "6":
		return ErrDenied
	case "8", "9", "10":
		return ErrNotPaired
	case "15":
		return ErrNoEntry
	}
	return fmt.Errorf("KeePassXC error %s: %s", code, text)
}

func connErr(err error) error {
	return fmt.Errorf("KeePassXC closed the connection (is it running, with Browser Integration enabled?): %w", err)
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func randomB64(n int) (string, error) {
	b := make([]byte, n)
	_, err := rand.Read(b)
	return b64(b), err
}

func newNonce() (*[24]byte, error) {
	var n [24]byte
	_, err := rand.Read(n[:])
	return &n, err
}

// increment adds one to the nonce as libsodium does: little endian, with carry.
func increment(n *[24]byte) {
	for i := range n {
		n[i]++
		if n[i] != 0 {
			return
		}
	}
}
