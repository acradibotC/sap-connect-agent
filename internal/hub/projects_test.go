package hub

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const projectYAML = `# my comment
version: 1
status: approved
default: std
variables:
  code: "[MV][FR][0-9]{3}"

scopes:
  std:
    title: Standard
    packages: ["ZNEW_*"]
    rules:
      - {type: DDLS, pattern: "^Z[CI]_{code}_[0-9]{2}$", example: ZI_VR001_01, note: "C view, off: true is text"}   
      - {type: CLAS, pattern: "^ZCL_", example: ZCL_A}

  # second scope
  old:
    title: Old
    packages: ["ZDEMO_OLD"]
    rules:
      - {type: DDLS, pattern: "^ZI_OLD_", example: ZI_OLD_A}
    exceptions:
      - ZI_LEGACY
`

const rulesMD = "# Rules\n\n> intro\n\n## 1. Code\n\n- Run ATC.\n- No `SELECT *`.\n\n## 2. History\n\nOnly new code.\n\n```abap\n## not a heading\n```\n\n## 3. Ask\n\n| A | B |\n|---|---|\n| x | y |\n"

func newProject(t *testing.T, eol string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(filepath.Join(dir, rulesDir, proposalsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "naming.yaml", strings.ReplaceAll(projectYAML, "\n", eol))
	put(t, dir, "rules.md", strings.ReplaceAll(rulesMD, "\n", eol))
	return dir
}

func put(t *testing.T, dir, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, rulesDir, filepath.FromSlash(name)), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rulesDir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSwitchRuleKeepsTheFile(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		src := []byte(strings.ReplaceAll(projectYAML, "\n", eol))
		for _, typ := range []string{"DDLS", "CLAS"} {
			off, err := switchRule(src, "std", typ, false)
			if err != nil {
				t.Fatal(err)
			}
			var n Naming
			if err := yaml.Unmarshal(off, &n); err != nil {
				t.Fatal(err)
			}
			if v, err := n.Judge(newObject{Type: typ, Name: "X", Package: "ZNEW_A"}); err != nil || v.Why != "off" {
				t.Fatalf("%s: %+v %v", typ, v, err)
			}
			if v, _ := n.Judge(newObject{Type: "DDLS", Name: "X", Package: "ZDEMO_OLD"}); v.Result != "bad" {
				t.Fatalf("the other scope changed: %+v", v)
			}
			on, err := switchRule(off, "std", typ, true)
			if err != nil || string(on) != string(src) {
				t.Fatalf("off and on again changed the file: %v\n%s", err, on)
			}
		}
		for _, bad := range [][2]string{{"std", "TABL"}, {"nope", "DDLS"}} {
			if _, err := switchRule(src, bad[0], bad[1], false); err == nil {
				t.Fatalf("switched a rule that is not there: %v", bad)
			}
		}
	}
}

func TestProposals(t *testing.T) {
	accept := func(t *testing.T, dir, body string) error {
		t.Helper()
		put(t, dir, "proposals/p.yaml", body)
		return DecideProposal(dir, "p.yaml", viewProposal(dir, "p.yaml").Hash, true)
	}
	for _, eol := range []string{"\n", "\r\n"} {
		dir := newProject(t, eol)
		for name, c := range map[string]struct{ body, file, want string }{
			"replace a rule": {`{title: A, naming: {scope: old, type: DDLS, pattern: "^ZI_OLD_\\w+$", example: ZI_OLD_B, note: 'say "x"'}}`,
				"naming.yaml", `      - {type: DDLS, pattern: "^ZI_OLD_\\w+$", example: "ZI_OLD_B", note: "say \"x\""}` + eol + "    exceptions:"},
			"add a rule": {`{title: B, naming: {scope: std, type: BDEF, same_as: DDLS}}`,
				"naming.yaml", "example: ZCL_A}" + eol + "      - {type: BDEF, same_as: DDLS}" + eol + eol + "  # second scope"},
			"add an exception":         {`{title: C, exception: {scope: old, name: zi_old2}}`, "naming.yaml", "- ZI_LEGACY" + eol + "      - ZI_OLD2" + eol},
			"first exception of scope": {`{title: D, exception: {scope: std, name: ZCX}}`, "naming.yaml", "    exceptions:" + eol + "      - ZCX" + eol + eol + "  # second scope"},
			"add a line":               {`{title: E, text: {file: rules.md, section: Code, new: "- Be kind."}}`, "rules.md", "- No `SELECT *`." + eol + "- Be kind." + eol + eol + "## 2. History"},
			"add after a code block":   {`{title: F, text: {file: rules.md, section: History, new: "- More."}}`, "rules.md", "```" + eol + eol + "- More." + eol + eol + "## 3. Ask"},
			"replace text":             {`{title: G, text: {file: rules.md, old: Run ATC., new: Run ATC twice.}}`, "rules.md", "- Run ATC twice." + eol},
			"remove a line":            {`{title: H, text: {file: rules.md, old: Only new code.}}`, "rules.md", "## 2. History" + eol + eol + eol + "```abap"},
		} {
			d := newProject(t, eol)
			if err := accept(t, d, c.body); err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			got := get(t, d, c.file)
			if !strings.Contains(got, c.want) {
				t.Errorf("%s: no %q in\n%s", name, c.want, got)
			}
			if eol == "\r\n" && strings.Count(got, "\n") != strings.Count(got, "\r\n") {
				t.Errorf("%s: mixed line ends", name)
			}
			if _, err := os.Stat(filepath.Join(d, rulesDir, proposalsDir, "p.yaml")); err == nil {
				t.Errorf("%s: the accepted proposal is still there", name)
			}
			if !strings.Contains(get(t, d, historyFile), "Duyệt đề xuất") {
				t.Errorf("%s: not in the history", name)
			}
		}
		before := get(t, dir, "naming.yaml") + get(t, dir, "rules.md")
		for name, body := range map[string]string{
			"unknown field":     `{title: A, namng: {}}`,
			"no title":          `{exception: {scope: old, name: ZX}}`,
			"two changes":       `{title: A, exception: {scope: old, name: ZX}, text: {file: rules.md, section: Code, new: x}}`,
			"bad pattern":       `{title: A, naming: {scope: std, type: TABL, pattern: "^(", example: ZX}}`,
			"example off":       `{title: A, naming: {scope: std, type: TABL, pattern: "^ZA", example: ZX}}`,
			"unknown scope":     `{title: A, naming: {scope: x, type: TABL, pattern: "^ZA", example: ZA}}`,
			"injected type":     `{title: A, naming: {scope: std, type: "TA}", pattern: "^ZA", example: ZA}}`,
			"injected name":     `{title: A, exception: {scope: old, name: "ZX\nstatus: draft"}}`,
			"other file":        `{title: A, text: {file: ../../x.md, section: Code, new: x}}`,
			"unknown section":   `{title: A, text: {file: rules.md, section: Nope, new: x}}`,
			"text not found":    `{title: A, text: {file: rules.md, old: nowhere, new: x}}`,
			"known exception":   `{title: A, exception: {scope: old, name: ZI_LEGACY}}`,
			"heading in a code": `{title: A, text: {file: rules.md, section: not a heading, new: x}}`,
		} {
			if err := accept(t, dir, body); err == nil {
				t.Errorf("%s: accepted", name)
			}
			if viewProposal(dir, "p.yaml").Problem == "" {
				t.Errorf("%s: the page shows no problem", name)
			}
		}
		if get(t, dir, "naming.yaml")+get(t, dir, "rules.md") != before {
			t.Fatal("a refused proposal changed a file")
		}
	}
	dir := newProject(t, "\n")
	put(t, dir, "proposals/p.yaml", `{title: A, exception: {scope: old, name: ZX}}`)
	seen := viewProposal(dir, "p.yaml").Hash
	put(t, dir, "proposals/p.yaml", `{title: A, exception: {scope: old, name: ZY}}`)
	if err := DecideProposal(dir, "p.yaml", seen, true); err == nil {
		t.Fatal("accepted content the user did not see")
	}
	put(t, dir, "proposals/p.yaml", `{broken`)
	if err := DecideProposal(dir, "p.yaml", viewProposal(dir, "p.yaml").Hash, false); err != nil {
		t.Fatal(err)
	}
	if err := DecideProposal(dir, "../naming.yaml", "", false); err == nil {
		t.Fatal("left the proposals folder")
	}
}

func TestProjectPage(t *testing.T) {
	useTempDir(t)
	dir := newProject(t, "\n")
	put(t, dir, "proposals/p.yaml", `{title: A, naming: {scope: old, type: DDLS, pattern: "^ZI_OLD_A", example: ZI_OLD_A}}`)
	addr, err := (&UI{}).Ensure()
	if err != nil {
		t.Fatal(err)
	}
	base := strings.SplitN(strings.TrimPrefix(addr, "http://"), "/", 2)[0]
	call := func(method, path string, q url.Values, out any) int {
		t.Helper()
		req, _ := http.NewRequest(method, "http://"+base+path+"?"+q.Encode(), nil)
		req.Header.Set("X-Hub-Key", strings.SplitN(addr, "#k=", 2)[1])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if out != nil {
			if err := json.Unmarshal(b, out); err != nil {
				t.Fatalf("%s: %v", b, err)
			}
		}
		return resp.StatusCode
	}
	d := url.Values{"dir": {dir}}
	if c := call("GET", "/api/project", d, nil); c != 404 {
		t.Fatalf("a folder that is not listed was read: %d", c)
	}
	if call("POST", "/api/projects", url.Values{"dir": {"demo"}}, nil) != 400 || call("POST", "/api/projects", url.Values{"dir": {dir + "x"}}, nil) != 400 {
		t.Fatal("a bad folder was listed")
	}
	rememberProject(filepath.Join(dir, "app", "src"))
	rememberProject(dir)
	var ps []ProjectInfo
	if call("GET", "/api/projects", nil, &ps); len(ps) != 1 || !ps[0].HasRules || ps[0].Name != "demo" {
		t.Fatalf("%+v", ps)
	}
	var v projectView
	if c := call("GET", "/api/project", d, &v); c != 200 || v.Problem != "" || len(v.Scopes) != 2 || v.Scopes[0].ID != "std" || len(v.Guidance) != 3 {
		t.Fatalf("%d %+v", c, v)
	}
	if g := v.Guidance[1].Items; len(g) != 2 || g[0].Kind != "p" || g[1].Text != "## not a heading" {
		t.Fatalf("%+v", g)
	}
	if len(v.Proposals) != 1 || v.Proposals[0].Current == nil || v.Proposals[0].Current.Pattern != "^ZI_OLD_" {
		t.Fatalf("%+v", v.Proposals)
	}
	var j Verdict
	if call("GET", "/api/project/check", url.Values{"dir": {dir}, "package": {"znew_a"}, "type": {"DDLS"}, "name": {"zi_x"}}, &j); j.Result != "bad" || j.Title != "Standard" {
		t.Fatalf("%+v", j)
	}
	if c := call("POST", "/api/project/rule", url.Values{"dir": {dir}, "scope": {"std"}, "type": {"DDLS"}, "on": {"false"}}, nil); c != 200 {
		t.Fatal(c)
	}
	p := url.Values{"dir": {dir}, "id": {"p.yaml"}, "hash": {v.Proposals[0].Hash}, "accept": {"true"}}
	if call("POST", "/api/project/proposal", p, nil) != 200 || call("POST", "/api/project/proposal", p, nil) != 400 {
		t.Fatal("accepting did not work once and only once")
	}
	if call("DELETE", "/api/projects", d, nil) != 200 || call("GET", "/api/project", d, nil) != 404 {
		t.Fatal("the project stayed listed")
	}
	if !hasRules(dir) {
		t.Fatal("taking a project off the list deleted its rules")
	}
}

func TestSkillAndTemplateProposals(t *testing.T) {
	dir := newProject(t, "\n")
	src := filepath.Join(dir, rulesDir, inboxDir)
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "BD.xlsx"), []byte("binary\x00data"), 0o644); err != nil {
		t.Fatal(err)
	}
	accept := func(body string) error {
		put(t, dir, "proposals/p.yaml", body)
		return DecideProposal(dir, "p.yaml", viewProposal(dir, "p.yaml").Hash, true)
	}
	skill := "{title: S, skill: {name: bd-dd, content: \"---\\nname: bd-dd\\ndescription: Write BD\\n---\\nSteps.\\n\"}}"
	if err := accept(skill); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{title: T, template: {name: BD.xlsx, copy_from: .sap/inbox/BD.xlsx}}`,
		`{title: T, template: {name: BD.xlsx, content: "v2"}}`,
		`{title: T, template: {name: head.abap, content: "* header"}}`,
	} {
		if err := accept(body); err != nil {
			t.Fatal(body, err)
		}
	}
	v := viewProject(dir)
	if len(v.Skills) != 1 || v.Skills[0].Description != "Write BD" || len(v.Templates) != 2 || v.Templates[0].Name != "BD.xlsx" || v.Templates[0].Old != 1 {
		t.Fatalf("%+v %+v", v.Skills, v.Templates)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, rulesDir, templatesDir, "BD.xlsx")); string(b) != "v2" || len(v.History) != 4 || !strings.Contains(v.History[0], "Duyệt") {
		t.Fatalf("%q %v", b, v.History)
	}
	put(t, dir, "proposals/p.yaml", `{title: T, template: {name: BD.xlsx, content: "v3"}}`)
	if pv := viewProposal(dir, "p.yaml"); !pv.Replaces || pv.Problem != "" {
		t.Fatalf("%+v", pv)
	}
	for name, body := range map[string]string{
		"skill name":       `{title: S, skill: {name: "../x", content: "---\nname: x\ndescription: y\n---\n"}}`,
		"no front matter":  `{title: S, skill: {name: x, content: "Steps"}}`,
		"template path":    `{title: T, template: {name: "../x.txt", content: "x"}}`,
		"hidden template":  `{title: T, template: {name: ".old", content: "x"}}`,
		"copy outside":     `{title: T, template: {name: x.txt, copy_from: ../../x.txt}}`,
		"copy absolute":    `{title: T, template: {name: x.txt, copy_from: "C:/Windows/win.ini"}}`,
		"copy missing":     `{title: T, template: {name: x.txt, copy_from: .sap/none.txt}}`,
		"content and copy": `{title: T, template: {name: x.txt, content: a, copy_from: .sap/rules.md}}`,
	} {
		if err := accept(body); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestGuardRestoresRuleFiles(t *testing.T) {
	dir := newProject(t, "\n")
	before, err := guardedFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "rules.md", "changed")
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "skills", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "skills", "x", "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "proposals/ok.yaml", "{title: A}")
	got := restoreGuarded(dir, before)
	if len(got) != 2 || get(t, dir, "rules.md") != rulesMD {
		t.Fatalf("%v %q", got, get(t, dir, "rules.md"))
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "x", "SKILL.md")); err == nil {
		t.Fatal("a new skill stayed")
	}
	if get(t, dir, "proposals/ok.yaml") == "" {
		t.Fatal("a proposal was removed")
	}
}

func TestChatArgsAndEnv(t *testing.T) {
	a := strings.Join(chatArgs("sonnet", "", `D:\p`), " ")
	for _, want := range []string{"--tools Read,Glob,Grep,Write", "Edit(.sap/proposals/**)", "--permission-mode dontAsk", "--strict-mcp-config"} {
		if !strings.Contains(a, want) {
			t.Errorf("no %q in %s", want, a)
		}
	}
	if strings.Contains(a, "Bash") || strings.Contains(a, "--resume") {
		t.Fatal(a)
	}
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "x")
	t.Setenv("SAP_PASSWORD", "x")
	t.Setenv("CLAUDE_CODE_GIT_BASH_PATH", `C:\bash.exe`)
	env := strings.Join(chatEnv(), "\n")
	if strings.Contains(env, "CLAUDECODE=") || strings.Contains(env, "SESSION_ID=") || strings.Contains(env, "SAP_PASSWORD") || !strings.Contains(env, "GIT_BASH_PATH") {
		t.Fatal("chat environment not cleaned")
	}
}

func TestPageSettings(t *testing.T) {
	useTempDir(t)
	if s := LoadPageSettings(); s.Lang != "vi" || s.Theme != "auto" {
		t.Fatalf("defaults: %+v", s)
	}
	addr, err := (&UI{}).Ensure()
	if err != nil {
		t.Fatal(err)
	}
	base := strings.SplitN(strings.TrimPrefix(addr, "http://"), "/", 2)[0]
	post := func(body string) int {
		req, _ := http.NewRequest(http.MethodPost, "http://"+base+"/api/settings", strings.NewReader(body))
		req.Header.Set("X-Hub-Key", strings.SplitN(addr, "#k=", 2)[1])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post(`{"lang":"ja","theme":"hcb"}`) != 200 {
		t.Fatal("settings refused")
	}
	if s := LoadPageSettings(); s.Lang != "ja" || s.Theme != "hcb" {
		t.Fatalf("not saved: %+v", s)
	}
	if post(`{"lang":"fr","theme":"hcb"}`) != 400 || post(`{"lang":"en","theme":"pink"}`) != 400 {
		t.Fatal("a bad setting was accepted")
	}
}
