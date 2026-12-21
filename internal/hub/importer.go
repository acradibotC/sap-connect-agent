package hub

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Candidate is a vsp MCP server found in the Claude configuration.
type Candidate struct {
	System
	From        string `json:"from"`
	HadPassword bool   `json:"hadPassword"`
	Exists      bool   `json:"exists"`
	Problem     string `json:"problem,omitempty"`
}

// ImportCandidates reads the sca-m servers of ~/.claude.json. Passwords are
// never copied: a server that had one is offered with the KeePassXC logon.
func ImportCandidates(reg *Registry) ([]Candidate, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return []Candidate{}, nil // Claude Code has no settings here yet: nothing to import
	}
	if err != nil {
		return nil, err
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	var out []Candidate
	for name, srv := range cfg.MCPServers {
		base := strings.ToLower(filepath.Base(srv.Command))
		if !strings.HasPrefix(base, "vsp") && !strings.HasPrefix(base, "sca-m") {
			continue
		}
		c := Candidate{From: name}
		s := &c.System
		s.ID = strings.ToLower(strings.TrimPrefix(name, "sap-"))
		s.Name = name
		val := func(flag, env string) string {
			for i, a := range srv.Args {
				if a == flag && i+1 < len(srv.Args) {
					return srv.Args[i+1]
				}
				if strings.HasPrefix(a, flag+"=") {
					return strings.TrimPrefix(a, flag+"=")
				}
			}
			return srv.Env[env]
		}
		on := func(flag, env string) bool {
			for _, a := range srv.Args {
				if a == flag || a == flag+"=true" {
					return true
				}
			}
			return strings.EqualFold(srv.Env[env], "true")
		}
		s.URL, s.Client, s.User, s.Language = val("--url", "SAP_URL"), val("--client", "SAP_CLIENT"), val("--user", "SAP_USER"), val("--language", "SAP_LANGUAGE")
		s.Kind = guessKind(s.URL, val("--system-kind", "SAP_SYSTEM_KIND"))
		c.HadPassword = val("--password", "SAP_PASSWORD") != ""
		switch {
		case on("--sso", "SAP_SSO"):
			s.Auth = AuthSSO
		case val("--cookie-file", "SAP_COOKIE_FILE") != "":
			s.Auth, s.CookieFile = AuthCookie, val("--cookie-file", "SAP_COOKIE_FILE")
		default:
			s.Auth = AuthKeePassXC
		}
		s.KeePassXCURL = val("--keepassxc-url", "SAP_KEEPASSXC_URL")
		s.Insecure = on("--insecure", "SAP_INSECURE")
		s.ReadOnly = on("--read-only", "SAP_READ_ONLY")
		s.BlockFreeSQL = on("--block-free-sql", "SAP_BLOCK_FREE_SQL")
		s.EnableTransports = on("--enable-transports", "SAP_ENABLE_TRANSPORTS")
		s.AllowTransportableEdits = on("--allow-transportable-edits", "SAP_ALLOW_TRANSPORTABLE_EDITS")
		if p := val("--allowed-packages", "SAP_ALLOWED_PACKAGES"); p != "" {
			s.AllowedPackages = strings.Split(p, ",")
		}
		_, c.Exists = reg.Find(s.ID)
		if err := s.Normalize(); err != nil {
			c.Problem = err.Error()
		}
		out = append(out, c)
	}
	return out, nil
}

func guessKind(u, flag string) string {
	switch strings.ToLower(flag) {
	case "btp-abap", "btp":
		return KindBTP
	case "s4-public-cloud":
		return KindS4Public
	}
	h := strings.ToLower(u)
	switch {
	case strings.Contains(h, ".hana.ondemand.com"):
		return KindBTP
	case strings.Contains(h, ".s4hana.cloud.sap"):
		return KindS4Public
	}
	return KindOnPrem
}
