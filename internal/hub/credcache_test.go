package hub

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/acradibotC/sap-connect-agent/internal/credcache"
)

func keepassSystem() System {
	return System{ID: "dev", Name: "Dev", Kind: KindOnPrem, URL: "https://dev.example.local", Client: "100", User: "TESTUSER",
		Auth: AuthKeePassXC, CredentialCacheHours: 8}
}

func TestChildArgsCarryTheCacheHours(t *testing.T) {
	s := keepassSystem()
	a := s.ChildArgs()
	i := slices.Index(a, "--credential-cache")
	if i < 0 || a[i+1] != "8h" {
		t.Fatalf("got %v", a)
	}
	s.CredentialCacheHours = 0.5
	if a := s.ChildArgs(); a[slices.Index(a, "--credential-cache")+1] != "0.5h" {
		t.Fatalf("got %v", a)
	}
	s.CredentialCacheHours = 0
	if slices.Contains(s.ChildArgs(), "--credential-cache") {
		t.Fatal("no hours, no flag")
	}
}

func TestCacheHoursAreBoundedAndOnlyForKeePassXC(t *testing.T) {
	s := keepassSystem()
	s.CredentialCacheHours = 25
	if err := s.Normalize(); err == nil || !strings.Contains(err.Error(), "24") {
		t.Fatalf("25 hours accepted: %v", err)
	}
	s = keepassSystem()
	s.Auth, s.CookieFile = AuthCookie, "c.txt"
	if err := s.Normalize(); err != nil || s.CredentialCacheHours != 0 {
		t.Fatalf("a cookie logon kept hours: %v %v", s.CredentialCacheHours, err)
	}
}

// The hub names the entry exactly as the system's sca-m does (cmd/sca-m
// keepassxc.go: --url, --client, --user, entry URL defaulting to --url).
func TestHubAndVspNameTheSameEntry(t *testing.T) {
	s := keepassSystem()
	want := credcache.Key(s.URL, s.Client, s.User, s.URL)
	t.Setenv("VSP_HUB_DIR", t.TempDir())
	c, err := s.CredentialCache()
	if err != nil {
		t.Fatal(err)
	}
	other, _ := credcache.Open(want, time.Hour)
	if !credcache.Supported() {
		t.Skip("no DPAPI here")
	}
	if err := other.Put("TESTUSER", "pw"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Until(); !ok {
		t.Fatal("the hub does not see the entry sca-m writes")
	}
}

func TestSwitchingTheCacheOffForgetsTheLogon(t *testing.T) {
	if !credcache.Supported() {
		t.Skip("no DPAPI here")
	}
	t.Setenv("VSP_HUB_DIR", t.TempDir())
	s := keepassSystem()
	if err := Save(&Registry{Systems: []System{s}}); err != nil {
		t.Fatal(err)
	}
	c, _ := s.CredentialCache()
	if err := c.Put("TESTUSER", "pw"); err != nil {
		t.Fatal(err)
	}
	u := &UI{}

	// The page reports it.
	rec := httptest.NewRecorder()
	u.state(rec, httptest.NewRequest("GET", "/api/state", nil))
	var st struct {
		Credcache map[string]string `json:"credcache"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Credcache["dev"] == "" {
		t.Fatalf("state does not show the kept logon: %s", rec.Body.String())
	}

	// Saving with 0 hours drops it.
	s.CredentialCacheHours = 0
	body, _ := json.Marshal(s)
	rec = httptest.NewRecorder()
	u.saveSystem(rec, httptest.NewRequest("POST", "/api/system?prev=dev", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := c.Until(); ok {
		t.Fatal("the logon survived switching the cache off")
	}
}

func TestForgetButtonAndDeleteDropTheLogon(t *testing.T) {
	if !credcache.Supported() {
		t.Skip("no DPAPI here")
	}
	t.Setenv("VSP_HUB_DIR", t.TempDir())
	s := keepassSystem()
	_ = Save(&Registry{Systems: []System{s}})
	c, _ := s.CredentialCache()
	u := &UI{}

	_ = c.Put("TESTUSER", "pw")
	rec := httptest.NewRecorder()
	u.forgetCredential(rec, httptest.NewRequest("POST", "/api/credcache/forget?id=dev", nil))
	if _, ok := c.Until(); ok || rec.Code != http.StatusOK {
		t.Fatalf("forget left the logon (%d)", rec.Code)
	}

	_ = c.Put("TESTUSER", "pw")
	rec = httptest.NewRecorder()
	u.deleteSystem(rec, httptest.NewRequest("DELETE", "/api/system?id=dev", nil))
	if _, ok := c.Until(); ok {
		t.Fatal("deleting the system left its logon")
	}
}
