package credcache

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func openIn(t *testing.T, ttl time.Duration) *Cache {
	t.Helper()
	t.Setenv("VSP_HUB_DIR", t.TempDir())
	c, err := Open(Key("https://dev.example.local", "100", "testuser", ""), ttl)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestKeyNamesOneLogon(t *testing.T) {
	a := Key("https://dev.example.local/", "100", "testuser", "")
	if a != Key("HTTPS://dev.example.local", "100", "TESTUSER", "") {
		t.Fatal("the same logon spelled differently must share an entry")
	}
	if a == Key("https://dev.example.local", "200", "testuser", "") || a == Key("https://dev.example.local", "100", "other", "") {
		t.Fatal("another client or user is another logon")
	}
}

func TestStoredLogonIsEncryptedAndExpires(t *testing.T) {
	if !Supported() {
		t.Skip("no DPAPI here")
	}
	c := openIn(t, time.Hour)
	now := time.Now()
	c.now = func() time.Time { return now }
	if err := c.Put("TESTUSER", "s3cret-pw"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(c.path)
	if strings.Contains(string(raw), "s3cret-pw") || strings.Contains(string(raw), "TESTUSER") {
		t.Fatal("the file holds the logon in clear")
	}
	if u, p, ok := c.Get(); !ok || u != "TESTUSER" || p != "s3cret-pw" {
		t.Fatalf("got %q %q %v", u, p, ok)
	}
	if until, ok := c.Until(); !ok || until.Unix() != now.Add(time.Hour).Unix() {
		t.Fatalf("until %v %v", until, ok)
	}
	c.now = func() time.Time { return now.Add(time.Hour + time.Second) }
	if _, _, ok := c.Get(); ok {
		t.Fatal("an expired logon was answered")
	}
	if _, err := os.Stat(c.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an expired entry was left on disk")
	}
}

func TestWrapAsksTheManagerOnceAndForgetEndsIt(t *testing.T) {
	if !Supported() {
		t.Skip("no DPAPI here")
	}
	c := openIn(t, time.Hour)
	asked := 0
	src := func(context.Context) (string, string, error) { asked++; return "TESTUSER", "pw", nil }
	w := Wrap(src, c)
	for range 3 {
		if _, _, err := w(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Fatalf("the manager was asked %d times", asked)
	}
	// A second process (a new session) finds it too.
	c2, _ := Open(Key("https://dev.example.local", "100", "testuser", ""), time.Hour)
	if _, _, err := Wrap(src, c2)(context.Background()); err != nil || asked != 1 {
		t.Fatalf("a new session asked again (%d)", asked)
	}
	// SAP refused it: forgotten, and the next logon asks the manager.
	_ = c.Forget()
	_, _, _ = w(context.Background())
	if asked != 2 {
		t.Fatalf("after Forget the manager was asked %d times, want 2", asked)
	}
}

func TestNoTTLNoCache(t *testing.T) {
	c := openIn(t, 0)
	asked := 0
	w := Wrap(func(context.Context) (string, string, error) { asked++; return "U", "P", nil }, c)
	_, _, _ = w(context.Background())
	_, _, _ = w(context.Background())
	if asked != 2 {
		t.Fatalf("asked %d", asked)
	}
	if _, err := os.Stat(c.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a cache with no ttl wrote a file")
	}
}

func TestAManagerFailureIsNotCached(t *testing.T) {
	c := openIn(t, time.Hour)
	denied := errors.New("denied")
	w := Wrap(func(context.Context) (string, string, error) { return "", "", denied }, c)
	if _, _, err := w(context.Background()); !errors.Is(err, denied) {
		t.Fatalf("got %v", err)
	}
	if _, ok := c.Until(); ok {
		t.Fatal("a failure left an entry")
	}
}
