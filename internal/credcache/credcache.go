// Package credcache keeps a logon from the password manager for a while, so a
// new session or a reconnect does not need the manager unlocked again.
//
// The user name and password are encrypted to the Windows user with DPAPI:
// only a process of that user on that machine can read them back, the way a
// browser keeps saved passwords. The expiry is fixed when the logon is stored
// (unlock once, good for the hours set), written in clear beside the blob so
// the hub can show it without decrypting anything. On other systems there is
// no cache: every logon goes to the password manager, as before.
package credcache

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrUnsupported means this system has no DPAPI to encrypt with.
var ErrUnsupported = errors.New("the logon cache needs Windows (DPAPI)")

// Supported reports whether a logon can be cached here.
func Supported() bool { return supported }

// MaxTTL caps how long a logon may be kept.
const MaxTTL = 24 * time.Hour

// Dir is where the cache files live: VSP_HUB_DIR, else sca-m under the user's
// configuration folder, then credcache.
func Dir() (string, error) {
	d := os.Getenv("VSP_HUB_DIR")
	if d == "" {
		c, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		d = filepath.Join(c, "vsp")
	}
	return filepath.Join(d, "credcache"), nil
}

// Key names the cache entry of one logon: the system, its client, the user
// and the password manager entry it comes from. Any of them changing is
// another logon, and finds no entry.
func Key(sapURL, client, user, entryURL string) string {
	norm := func(s string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), "/")) }
	sum := sha256.Sum256([]byte(norm(sapURL) + "\n" + strings.TrimSpace(client) + "\n" + strings.ToUpper(strings.TrimSpace(user)) + "\n" + norm(entryURL)))
	return hex.EncodeToString(sum[:12])
}

// Cache is one logon's entry.
type Cache struct {
	path string
	ttl  time.Duration
	now  func() time.Time
}

// Open names the entry for key, kept for ttl when stored (capped at MaxTTL).
func Open(key string, ttl time.Duration) (*Cache, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	if ttl > MaxTTL {
		ttl = MaxTTL
	}
	return &Cache{path: filepath.Join(dir, key+".bin"), ttl: ttl, now: time.Now}, nil
}

type logon struct {
	User string `json:"u"`
	Pass string `json:"p"`
}

// Until is when the stored logon expires; false when there is none in force.
func (c *Cache) Until() (time.Time, bool) {
	exp, _, err := c.readFile()
	if err != nil || !c.now().Before(exp) {
		return time.Time{}, false
	}
	return exp, true
}

// Get returns the stored logon while it is in force. An expired or unreadable
// entry is removed.
func (c *Cache) Get() (user, pass string, ok bool) {
	exp, blob, err := c.readFile()
	if err != nil {
		return "", "", false
	}
	if !c.now().Before(exp) {
		_ = c.Forget()
		return "", "", false
	}
	plain, err := unprotect(blob)
	if err != nil {
		_ = c.Forget()
		return "", "", false
	}
	var l logon
	err = json.Unmarshal(plain, &l)
	wipe(plain)
	if err != nil || l.User == "" || l.Pass == "" {
		_ = c.Forget()
		return "", "", false
	}
	return l.User, l.Pass, true
}

// Put stores the logon for the cache's ttl from now.
func (c *Cache) Put(user, pass string) error {
	if c.ttl <= 0 {
		return nil
	}
	plain, err := json.Marshal(logon{User: user, Pass: pass})
	if err != nil {
		return err
	}
	blob, err := protect(plain)
	wipe(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	exp := c.now().Add(c.ttl).Unix()
	body := strconv.FormatInt(exp, 10) + "\n" + base64.StdEncoding.EncodeToString(blob) + "\n"
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Forget removes the entry; one that is not there is no error.
func (c *Cache) Forget() error {
	err := os.Remove(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (c *Cache) readFile() (time.Time, []byte, error) {
	b, err := os.ReadFile(c.path)
	if err != nil {
		return time.Time{}, nil, err
	}
	head, rest, found := strings.Cut(string(b), "\n")
	if !found {
		return time.Time{}, nil, fmt.Errorf("credcache: malformed entry")
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(head), 10, 64)
	if err != nil {
		return time.Time{}, nil, fmt.Errorf("credcache: malformed expiry")
	}
	blob, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
	if err != nil {
		return time.Time{}, nil, fmt.Errorf("credcache: malformed entry")
	}
	return time.Unix(sec, 0), blob, nil
}

// Source is the shape of a password manager lookup (adt.CredentialSource).
type Source = func(ctx context.Context) (user, password string, err error)

// Wrap answers from the cache while a logon is in force, and otherwise asks
// src and stores what it answers. A failure to store costs only the cache.
func Wrap(src Source, c *Cache) Source {
	if c == nil || c.ttl <= 0 || !Supported() {
		return src
	}
	return func(ctx context.Context) (string, string, error) {
		if u, p, ok := c.Get(); ok {
			return u, p, nil
		}
		u, p, err := src(ctx)
		if err == nil && u != "" && p != "" {
			_ = c.Put(u, p)
		}
		return u, p, err
	}
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
