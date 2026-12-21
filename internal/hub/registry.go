// Package hub serves every SAP system of the user through one MCP server.
//
// The systems live in a registry file the user edits through the hub's own
// page (never through Claude): connection, logon method and permissions, but
// no password. Each system is served by a child sca-m process started on first
// use with arguments derived from its entry, so the child's own logon and
// safety code does the work.
package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/acradibotC/sap-connect-agent/internal/credcache"
	"github.com/acradibotC/sap-connect-agent/pkg/wincred"
)

// RegistryFileName is distinctive on purpose: the guard hook looks for it.
const RegistryFileName = "sap-systems.json"

// System kinds.
const (
	KindBTP       = "btp"
	KindS4Public  = "s4-public"
	KindS4Private = "s4-private"
	KindOnPrem    = "onprem"
	KindLegacy    = "legacy"
)

// Logon methods. None of them keeps a password in the registry.
const (
	AuthKeePassXC = "keepassxc"
	AuthWinCred   = "wincred" // the Windows Credential Manager, written by the management page
	AuthSSO       = "sso"
	AuthCookie    = "cookie"
)

// System is one SAP system and what Claude may do on it.
type System struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	URL      string `json:"url,omitempty"` // empty: no ADT, SAP GUI only
	Client   string `json:"client"`
	Language string `json:"language,omitempty"`
	User     string `json:"user,omitempty"`

	Auth         string `json:"auth"`
	CookieFile   string `json:"cookieFile,omitempty"`
	KeePassXCURL string `json:"keepassxcUrl,omitempty"`
	// CredentialCacheHours keeps a KeePassXC logon this many hours, encrypted
	// to the Windows user, so a new session within them needs no unlocked
	// KeePassXC. Zero keeps nothing.
	CredentialCacheHours float64 `json:"credentialCacheHours,omitempty"`
	Insecure             bool    `json:"insecure,omitempty"`

	ReadOnly                bool     `json:"readOnly"`
	AllowedPackages         []string `json:"allowedPackages,omitempty"`
	EnableTransports        bool     `json:"enableTransports,omitempty"`
	AllowTransportableEdits bool     `json:"allowTransportableEdits,omitempty"`
	BlockFreeSQL            bool     `json:"blockFreeSQL,omitempty"`

	// GUILogonEntry names the SAP Logon entry for work only SAP GUI can do.
	GUILogonEntry string `json:"guiLogonEntry,omitempty"`
	// Projects limits the system to these folders; empty means every project.
	Projects []string `json:"projects,omitempty"`
	Notes    string   `json:"notes,omitempty"`
	// Disabled keeps the entry but hides the system from Claude.
	Disabled bool `json:"disabled,omitempty"`
}

// Registry is the whole file.
type Registry struct {
	Version int      `json:"version"`
	Systems []System `json:"systems"`
}

// Dir is where the hub keeps its files: VSP_HUB_DIR, else sca-m under the
// user's configuration folder.
func Dir() (string, error) {
	if d := os.Getenv("VSP_HUB_DIR"); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "vsp"), nil
}

// RegistryPath is the registry file.
func RegistryPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, RegistryFileName), nil
}

// Load reads the registry; a missing file is an empty registry.
func Load() (*Registry, error) {
	p, err := RegistryPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return &Registry{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var r Registry
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", p, err)
	}
	return &r, nil
}

// Save validates and writes the registry atomically.
func Save(r *Registry) error {
	seen := map[string]bool{}
	for i := range r.Systems {
		if err := r.Systems[i].Normalize(); err != nil {
			return fmt.Errorf("%s: %w", r.Systems[i].ID, err)
		}
		if seen[r.Systems[i].ID] {
			return fmt.Errorf("two systems are called %q", r.Systems[i].ID)
		}
		seen[r.Systems[i].ID] = true
	}
	r.Version = 1
	p, err := RegistryPath()
	if err != nil {
		return err
	}
	return writeFileAtomic(p, r)
}

func writeFileAtomic(p string, v any) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Find returns the system with this id.
func (r *Registry) Find(id string) (*System, bool) {
	for i := range r.Systems {
		if strings.EqualFold(r.Systems[i].ID, id) {
			return &r.Systems[i], true
		}
	}
	return nil, false
}

// Visible lists the switched-on systems a project may use.
func (r *Registry) Visible(project string) []System {
	var out []System
	for _, s := range r.Systems {
		if !s.Disabled && s.VisibleIn(project) {
			out = append(out, s)
		}
	}
	return out
}

// VisibleIn reports whether project (a folder) may use the system.
func (s System) VisibleIn(project string) bool {
	if len(s.Projects) == 0 {
		return true
	}
	for _, p := range s.Projects {
		if within(project, p) {
			return true
		}
	}
	return false
}

func within(path, root string) bool {
	norm := func(p string) string {
		p = filepath.Clean(strings.TrimSpace(p))
		if runtime.GOOS == "windows" {
			p = strings.ToLower(p)
		}
		return p
	}
	path, root = norm(path), norm(root)
	if path == "." || root == "." {
		return false
	}
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Normalize tidies an entry and refuses one that cannot work.
func (s *System) Normalize() error {
	s.ID = strings.ToLower(strings.TrimSpace(s.ID))
	s.Name = strings.TrimSpace(s.Name)
	s.URL = strings.TrimRight(strings.TrimSpace(s.URL), "/")
	s.Client = strings.TrimSpace(s.Client)
	s.User = strings.TrimSpace(s.User)
	s.Language = strings.ToUpper(strings.TrimSpace(s.Language))
	s.GUILogonEntry = strings.TrimSpace(s.GUILogonEntry)
	if !idPattern.MatchString(s.ID) {
		return errors.New("the id must be 1-40 lower-case letters, digits, - or _")
	}
	if s.Name == "" {
		s.Name = s.ID
	}
	switch s.Kind {
	case KindBTP, KindS4Public, KindS4Private, KindOnPrem, KindLegacy:
	default:
		return fmt.Errorf("unknown system kind %q", s.Kind)
	}
	if s.URL == "" && s.GUILogonEntry == "" {
		return errors.New("give an ADT URL, an SAP Logon entry, or both")
	}
	if s.URL != "" {
		u, err := url.Parse(s.URL)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
			return errors.New("the URL must be http(s)://host[:port], without a user or password in it")
		}
		if u.Scheme == "http" && s.IsCloud() {
			return errors.New("SAP cloud systems are reached over https")
		}
		if len(s.Client) != 3 || strings.Trim(s.Client, "0123456789") != "" {
			return errors.New("the client must be three digits")
		}
		switch s.Auth {
		case AuthKeePassXC:
			if s.User == "" && !s.IsCloud() {
				return errors.New("a KeePassXC logon to this kind of system needs the SAP user name")
			}
		case AuthWinCred:
			if strings.TrimSpace(s.User) == "" {
				return errors.New("a Windows Credential Manager logon needs the SAP user name (or the e-mail of a cloud logon)")
			}
		case AuthSSO:
		case AuthCookie:
			if strings.TrimSpace(s.CookieFile) == "" {
				return errors.New("a cookie logon needs the cookie file")
			}
		default:
			return fmt.Errorf("unknown logon method %q", s.Auth)
		}
	}
	if s.Auth != AuthKeePassXC || s.URL == "" {
		s.CredentialCacheHours = 0
	}
	if s.CredentialCacheHours < 0 || s.CredentialCacheHours > credcache.MaxTTL.Hours() {
		return fmt.Errorf("keep the logon between 0 and %.0f hours", credcache.MaxTTL.Hours())
	}
	var pk []string
	for _, p := range s.AllowedPackages {
		if p = strings.ToUpper(strings.TrimSpace(p)); p != "" && !slices.Contains(pk, p) {
			pk = append(pk, p)
		}
	}
	s.AllowedPackages = pk
	var pr []string
	for _, p := range s.Projects {
		if p = strings.TrimSpace(p); p != "" {
			pr = append(pr, filepath.Clean(p))
		}
	}
	s.Projects = pr
	return nil
}

// CredentialCache is the entry the system's sca-m keeps its KeePassXC logon
// in, named exactly as that sca-m names it (--url, --client, --user, and the
// KeePassXC entry URL, which defaults to the system URL).
func (s System) CredentialCache() (*credcache.Cache, error) {
	entry := s.KeePassXCURL
	if entry == "" {
		entry = s.URL
	}
	ttl := time.Duration(s.CredentialCacheHours * float64(time.Hour))
	return credcache.Open(credcache.Key(s.URL, s.Client, s.User, entry), ttl)
}

// WinCredTarget is the Credential Manager entry the system's sca-m reads its
// password from (--wincred): the same name that sca-m derives.
func (s System) WinCredTarget() string { return wincred.Target(s.URL, s.Client, s.User) }

// IsCloud reports whether the system logs on at an identity provider.
func (s System) IsCloud() bool { return s.Kind == KindBTP || s.Kind == KindS4Public }

// HasADT reports whether Claude can reach the system through ADT.
func (s System) HasADT() bool { return s.URL != "" }

func (s System) systemKindFlag() string {
	switch s.Kind {
	case KindBTP:
		return "btp-abap"
	case KindS4Public:
		return "s4-public-cloud"
	}
	return "onprem"
}

// ChildArgs are the arguments of the sca-m process that serves the system.
// They carry no secret.
func (s System) ChildArgs() []string {
	a := []string{"--url", s.URL, "--client", s.Client, "--mode", "hyperfocused", "--system-kind", s.systemKindFlag()}
	if s.Language != "" {
		a = append(a, "--language", s.Language)
	}
	switch s.Auth {
	case AuthKeePassXC:
		a = append(a, "--keepassxc")
		if s.User != "" {
			a = append(a, "--user", s.User)
		}
		if s.KeePassXCURL != "" {
			a = append(a, "--keepassxc-url", s.KeePassXCURL)
		}
		if s.CredentialCacheHours > 0 {
			a = append(a, "--credential-cache", strconv.FormatFloat(s.CredentialCacheHours, 'f', -1, 64)+"h")
		}
	case AuthWinCred:
		a = append(a, "--wincred", "--user", s.User)
	case AuthSSO:
		a = append(a, "--sso")
	case AuthCookie:
		a = append(a, "--cookie-file", s.CookieFile)
	}
	if s.Insecure {
		a = append(a, "--insecure")
	}
	if s.ReadOnly {
		a = append(a, "--read-only")
	}
	if s.BlockFreeSQL {
		a = append(a, "--block-free-sql")
	}
	if len(s.AllowedPackages) > 0 {
		a = append(a, "--allowed-packages", strings.Join(s.AllowedPackages, ","))
	}
	if s.EnableTransports {
		a = append(a, "--enable-transports")
	}
	if s.AllowTransportableEdits {
		a = append(a, "--allow-transportable-edits")
	}
	return a
}

// Summary describes the system to Claude in one line.
func (s System) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", s.ID, s.Name)
	kinds := map[string]string{KindBTP: "BTP ABAP", KindS4Public: "S/4HANA Public Cloud", KindS4Private: "S/4HANA Private Cloud", KindOnPrem: "on-premise", KindLegacy: "legacy"}
	fmt.Fprintf(&b, " (%s", kinds[s.Kind])
	if s.Client != "" {
		fmt.Fprintf(&b, ", client %s", s.Client)
	}
	b.WriteString(")")
	if !s.HasADT() {
		fmt.Fprintf(&b, " - no ADT; SAP GUI only, SAP Logon entry %q", s.GUILogonEntry)
		return b.String()
	}
	switch {
	case s.ReadOnly:
		b.WriteString(" - read only")
	case slices.Contains(s.AllowedPackages, "*"):
		b.WriteString(" - writes in any package (the list holds *)")
	case len(s.AllowedPackages) > 0:
		fmt.Fprintf(&b, " - writes only in %s", strings.Join(s.AllowedPackages, ", "))
	default:
		b.WriteString(" - writes in any package")
	}
	if s.GUILogonEntry != "" {
		fmt.Fprintf(&b, "; SAP GUI fallback: SAP Logon entry %q", s.GUILogonEntry)
	}
	return b.String()
}

// Status is the outcome of the last connection test of each system, kept
// apart from the registry so a test never rewrites the user's settings.
type Status struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Message string    `json:"message"`
}

func statusPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "sap-status.json"), nil
}

// LoadStatus reads the test results.
func LoadStatus() map[string]Status {
	out := map[string]Status{}
	if p, err := statusPath(); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(b, &out)
		}
	}
	return out
}

// SaveStatus records one test result.
func SaveStatus(id string, st Status) error {
	p, err := statusPath()
	if err != nil {
		return err
	}
	all := LoadStatus()
	all[id] = st
	return writeFileAtomic(p, all)
}
