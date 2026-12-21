package hub

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func useTempDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("VSP_HUB_DIR", d)
	return d
}

func sample() System {
	return System{ID: "dev", Name: "Dev", Kind: KindOnPrem, URL: "https://dev.example.local:44300/", Client: "100", User: "TESTUSER",
		Auth: AuthKeePassXC, AllowedPackages: []string{" zdemo* ", "$TMP", "ZDEMO*"}, Projects: []string{`C:\work\demo\`}}
}

func TestNormalizeAndArgs(t *testing.T) {
	s := sample()
	if err := s.Normalize(); err != nil {
		t.Fatal(err)
	}
	if s.URL != "https://dev.example.local:44300" || !slices.Equal(s.AllowedPackages, []string{"ZDEMO*", "$TMP"}) {
		t.Fatalf("%+v", s)
	}
	a := strings.Join(s.ChildArgs(), " ")
	for _, want := range []string{"--keepassxc --user TESTUSER", "--system-kind onprem", "--allowed-packages ZDEMO*,$TMP", "--mode hyperfocused"} {
		if !strings.Contains(a, want) {
			t.Errorf("args %q lack %q", a, want)
		}
	}
	if strings.Contains(strings.ToLower(a), "password") {
		t.Fatalf("args carry a password flag: %s", a)
	}
}

func TestNormalizeRefuses(t *testing.T) {
	for name, edit := range map[string]func(*System){
		"bad id":           func(s *System) { s.ID = "Dev System" },
		"user in url":      func(s *System) { s.URL = "https://u:p@dev.example.local" },
		"client":           func(s *System) { s.Client = "1" },
		"no adt no gui":    func(s *System) { s.URL = "" },
		"cloud over http":  func(s *System) { s.Kind, s.URL = KindBTP, "http://x.example" },
		"cookie, no file":  func(s *System) { s.Auth = AuthCookie },
		"keepass, no user": func(s *System) { s.User = "" },
		"unknown kind":     func(s *System) { s.Kind = "mainframe" },
	} {
		t.Run(name, func(t *testing.T) {
			s := sample()
			edit(&s)
			if s.Normalize() == nil {
				t.Fatal("accepted")
			}
		})
	}
	s := sample()
	s.Kind, s.URL, s.User = KindS4Public, "https://x.s4hana.cloud.sap", ""
	if err := s.Normalize(); err != nil {
		t.Fatalf("a cloud system may leave the user to KeePassXC: %v", err)
	}
	g := System{ID: "old", Kind: KindLegacy, GUILogonEntry: "ECC"}
	if err := g.Normalize(); err != nil || g.HasADT() {
		t.Fatalf("a SAP GUI only system: %v", err)
	}
}

func TestVisibleByProject(t *testing.T) {
	s := sample()
	_ = s.Normalize()
	all := System{ID: "all"}
	for p, want := range map[string]bool{`C:\work\demo`: true, `c:\WORK\demo\sub`: true, `C:\work\demo2`: false, `C:\other`: false} {
		if got := s.VisibleIn(p); got != want && (filepath.Separator == '\\' || !strings.Contains(p, `\`)) {
			t.Errorf("%s: %v", p, got)
		}
	}
	if !all.VisibleIn(`C:\anything`) {
		t.Fatal("a system without projects is for every project")
	}
}

func TestSaveLoadAndStatus(t *testing.T) {
	useTempDir(t)
	r := &Registry{Systems: []System{sample()}}
	if err := Save(r); err != nil {
		t.Fatal(err)
	}
	dup := &Registry{Systems: []System{sample(), sample()}}
	if Save(dup) == nil {
		t.Fatal("two systems with one id were saved")
	}
	got, err := Load()
	if err != nil || len(got.Systems) != 1 || got.Systems[0].ID != "dev" {
		t.Fatalf("%+v %v", got, err)
	}
	_ = SaveStatus("dev", Status{OK: true, Message: "ok"})
	if !LoadStatus()["dev"].OK {
		t.Fatal("status lost")
	}
}

func TestGuard(t *testing.T) {
	d := useTempDir(t)
	for name, tc := range map[string]struct {
		in   string
		deny bool
	}{
		"edit registry":   {`{"tool_name":"Edit","tool_input":{"file_path":` + q(filepath.Join(d, RegistryFileName)) + `}}`, true},
		"write elsewhere": {`{"tool_name":"Write","tool_input":{"file_path":"C:/work/x.go"}}`, false},
		"read registry":   {`{"tool_name":"Read","tool_input":{"file_path":` + q(filepath.Join(d, RegistryFileName)) + `}}`, false},
		"shell write":     {`{"tool_name":"Bash","tool_input":{"command":"echo {} > ~/.config/vsp/sap-systems.json"}}`, true},
		"shell node":      {`{"tool_name":"PowerShell","tool_input":{"command":"node -e \"fs.writeFileSync('sap-systems.json',x)\""}}`, true},
		"node read":       {`{"tool_name":"Bash","tool_input":{"command":"node -e \"console.log(require('./sap-systems.json'))\""}}`, false},
		"python write":    {`{"tool_name":"Bash","tool_input":{"command":"python -c \"open('sap-systems.json','w').write(x)\""}}`, true},
		"shell read":      {`{"tool_name":"Bash","tool_input":{"command":"cat sap-systems.json"}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			if deny, _ := GuardDecision(strings.NewReader(tc.in)); deny != tc.deny {
				t.Fatalf("deny = %v", deny)
			}
		})
	}
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestUIRefusesWithoutKeyAndForeignHosts(t *testing.T) {
	useTempDir(t)
	u := &UI{}
	addr, err := u.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	base := strings.SplitN(strings.TrimPrefix(addr, "http://"), "/", 2)[0]
	key := strings.SplitN(addr, "#k=", 2)[1]
	do := func(host, k, origin string) int {
		req, _ := http.NewRequest(http.MethodGet, "http://"+base+"/api/state", nil)
		if host != "" {
			req.Host = host
		}
		if k != "" {
			req.Header.Set("X-Hub-Key", k)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := do("", key, ""); c != 200 {
		t.Fatalf("with key: %d", c)
	}
	if c := do("", "", ""); c != 401 {
		t.Fatalf("without key: %d", c)
	}
	if c := do("evil.example:80", key, ""); c != 403 {
		t.Fatalf("rebinding host: %d", c)
	}
	if c := do("", key, "http://evil.example"); c != 403 {
		t.Fatalf("foreign origin: %d", c)
	}
	if err := Save(&Registry{Systems: []System{sample()}}); err != nil {
		t.Fatal(err)
	}
	post := func(q string) int {
		req, _ := http.NewRequest(http.MethodPost, "http://"+base+"/api/toggle?"+q, nil)
		req.Header.Set("X-Hub-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post("id=dev&field=readOnly&on=true") != 200 || post("id=dev&field=disabled&on=true") != 200 {
		t.Fatal("toggle refused")
	}
	if r, _ := Load(); !r.Systems[0].ReadOnly || !r.Systems[0].Disabled || r.Systems[0].URL == "" {
		t.Fatalf("toggle lost or changed settings: %+v", r.Systems[0])
	}
	if post("id=dev&field=url&on=true") != 400 || post("id=nope&field=disabled&on=true") != 404 {
		t.Fatal("a bad toggle was accepted")
	}
	again, _ := (&UI{}).Ensure()
	if again != addr {
		t.Fatalf("a second hub started another page: %s vs %s", again, addr)
	}
	newer, err := (&UI{Pool: NewPool("unused", "next")}).Ensure()
	if err != nil || newer == addr {
		t.Fatalf("a hub of a newer build reused the old page: %s, %v", newer, err)
	}
}

func TestImportNeverCopiesPasswords(t *testing.T) {
	useTempDir(t)
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	cfg := `{"mcpServers":{
	  "dev-100":{"command":"D:/Agents/vsp.exe","env":{"SAP_URL":"https://dev.example.local","SAP_USER":"TESTUSER","SAP_PASSWORD":"hunter2","SAP_CLIENT":"324","SAP_ALLOWED_PACKAGES":"Z*,$TMP"}},
	  "sap-tdd":{"command":"sca-m.exe","args":["--url","https://my000000.s4hana.cloud.sap","--client","080","--sso","--enable-transports"]},
	  "other":{"command":"npx","args":["x"]}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := ImportCandidates(&Registry{})
	if err != nil || len(c) != 2 {
		t.Fatalf("%v %v", c, err)
	}
	b, _ := json.Marshal(c)
	if strings.Contains(string(b), "hunter2") {
		t.Fatal("a password was copied")
	}
	for _, x := range c {
		switch x.From {
		case "dev-100":
			if x.Auth != AuthKeePassXC || !x.HadPassword || x.Kind != KindOnPrem || len(x.AllowedPackages) != 2 {
				t.Errorf("%+v", x)
			}
		case "sap-tdd":
			if x.ID != "tdd" || x.Auth != AuthSSO || x.Kind != KindS4Public || !x.EnableTransports || x.Problem != "" {
				t.Errorf("%+v", x)
			}
		}
	}
}

func TestParsePackages(t *testing.T) {
	for name, tc := range map[string]struct {
		text      string
		want      int
		truncated bool
	}{
		"array":   {`[{"Type":"DEVC/K","Name":"ZA","Description":"a"},{"Type":"CLAS/OC","Name":"ZCL"}]`, 1, false},
		"wrapped": {`{"results":[{"Type":"DEVC/K","Name":"ZA"},{"Type":"DEVC/K","Name":"ZB"}],"truncated":"showing 2"}`, 2, true},
		"none":    {`null`, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, trunc, err := parsePackages(tc.text)
			if err != nil || len(got) != tc.want || trunc != tc.truncated {
				t.Fatalf("%v %v %v", got, trunc, err)
			}
		})
	}
}

func TestHubRefusesSystemsOfOtherProjects(t *testing.T) {
	useTempDir(t)
	if err := Save(&Registry{Systems: []System{sample()}}); err != nil {
		t.Fatal(err)
	}
	h := &Hub{Pool: NewPool("unused", "test"), Project: `C:\elsewhere`}
	if _, err := h.system("dev"); err == nil || !strings.Contains(err.Error(), "no SAP system") {
		t.Fatalf("got %v", err)
	}
	h.Project = `C:\work\demo`
	if _, err := h.system("dev"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.sapDescription(), "dev: Dev") {
		t.Fatal(h.sapDescription())
	}
	reg, _ := Load()
	reg.Systems[0].Disabled = true
	if err := Save(reg); err != nil {
		t.Fatal(err)
	}
	if _, err := h.system("dev"); err == nil || !strings.Contains(err.Error(), "switched off") {
		t.Fatalf("a switched-off system was served: %v", err)
	}
	if strings.Contains(h.sapDescription(), "dev: Dev") {
		t.Fatal("a switched-off system is still listed")
	}
	gui := System{ID: "ecc", Kind: KindLegacy, GUILogonEntry: "ECC"}
	if _, err := h.Pool.Call(context.Background(), gui, nil); err == nil || !strings.Contains(err.Error(), "SAP GUI") {
		t.Fatalf("got %v", err)
	}
}
