package keepassxc

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/nacl/box"
)

type entry struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// fakeKeePass speaks the server side of the protocol over a pipe.
type fakeKeePass struct {
	entries   []entry
	errorCode map[string]int
	badNonce  bool
	gotURL    string
}

func (f *fakeKeePass) serve(conn net.Conn) {
	defer conn.Close()
	pub, sec, _ := box.GenerateKey(rand.Reader)
	var peer *[32]byte
	send := func(v any) {
		b, _ := json.Marshal(v)
		_ = binary.Write(conn, binary.LittleEndian, uint32(len(b)))
		_, _ = conn.Write(b)
	}
	for {
		var n uint32
		if binary.Read(conn, binary.LittleEndian, &n) != nil {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(conn, b); err != nil {
			return
		}
		var m map[string]string
		_ = json.Unmarshal(b, &m)
		action := m["action"]
		raw, _ := base64.StdEncoding.DecodeString(m["nonce"])
		nonce := (*[24]byte)(raw)
		send(map[string]string{"action": "database-unlocked"}) // unsolicited
		if action == "change-public-keys" {
			k, _ := base64.StdEncoding.DecodeString(m["publicKey"])
			peer = (*[32]byte)(k)
			increment(nonce)
			send(map[string]string{"action": action, "publicKey": b64(pub[:]), "nonce": b64(nonce[:]), "success": "true"})
			continue
		}
		if code := f.errorCode[action]; code != 0 {
			send(map[string]any{"action": action, "errorCode": code, "error": "refused"})
			continue
		}
		sealed, _ := base64.StdEncoding.DecodeString(m["message"])
		plain, ok := box.Open(nil, sealed, nonce, peer, sec)
		if !ok {
			return
		}
		var req map[string]any
		_ = json.Unmarshal(plain, &req)
		answer := map[string]any{"success": "true", "id": "vsp"}
		if action == "get-logins" {
			f.gotURL, _ = req["url"].(string)
			answer["entries"] = f.entries
		}
		if !f.badNonce {
			increment(nonce)
		}
		out, _ := json.Marshal(answer)
		send(map[string]string{"action": action, "message": b64(box.Seal(nil, out, nonce, peer, sec)), "nonce": b64(nonce[:])})
	}
}

func connect(t *testing.T, f *fakeKeePass) *Client {
	t.Helper()
	a, b := net.Pipe()
	go f.serve(b)
	t.Cleanup(func() { a.Close() })
	c, err := newClient(a)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPairAndLogin(t *testing.T) {
	f := &fakeKeePass{entries: []entry{{"OTHER", "x"}, {"TestUser", "s3cret"}}}
	c := connect(t, f)
	a, err := c.Pair()
	if err != nil || a.ID != "vsp" || a.Key == "" {
		t.Fatalf("pair: %+v, %v", a, err)
	}
	l, err := c.Login(a, "https://dev.example.local", "TESTUSER")
	if err != nil || l.Password != "s3cret" {
		t.Fatalf("login: %v, %v", l, err)
	}
	if f.gotURL != "https://dev.example.local" {
		t.Fatalf("asked for %q", f.gotURL)
	}
	if s := fmt.Sprintf("%v %+v %#v", l, l, l); strings.Contains(s, "s3cret") {
		t.Fatalf("formatting leaks the password: %s", s)
	}
}

func TestLoginRefusals(t *testing.T) {
	a := Association{ID: "vsp", Key: "k"}
	for name, tc := range map[string]struct {
		f    fakeKeePass
		user string
		want error
	}{
		"locked":     {fakeKeePass{errorCode: map[string]int{"test-associate": 1}}, "U", ErrLocked},
		"not paired": {fakeKeePass{errorCode: map[string]int{"test-associate": 8}}, "U", ErrNotPaired},
		"denied":     {fakeKeePass{errorCode: map[string]int{"get-logins": 6}}, "U", ErrDenied},
		"none":       {fakeKeePass{errorCode: map[string]int{"get-logins": 15}}, "U", ErrNoEntry},
		"other user": {fakeKeePass{entries: []entry{{"A", "p"}}}, "U", ErrOtherUser},
		"ambiguous":  {fakeKeePass{entries: []entry{{"U", "p1"}, {"u", "p2"}}}, "U", ErrAmbiguous},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := connect(t, &tc.f).Login(a, "https://x", tc.user); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestReplayedAnswerIsRefused(t *testing.T) {
	if _, err := connect(t, &fakeKeePass{badNonce: true}).Pair(); err == nil {
		t.Fatal("an answer with the request's own nonce was accepted")
	}
}

func TestIncrementCarries(t *testing.T) {
	n := [24]byte{0xff, 0xff, 1}
	increment(&n)
	if n != [24]byte{0, 0, 2} {
		t.Fatalf("got %v", n)
	}
}

func TestStore(t *testing.T) {
	t.Setenv("VSP_KEEPASSXC_FILE", filepath.Join(t.TempDir(), "d", "k.json"))
	if _, err := Load(); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("got %v", err)
	}
	want := Association{ID: "vsp", Key: "k"}
	if _, err := Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(); err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
}
