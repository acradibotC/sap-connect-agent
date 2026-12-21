package hub

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// The chat on the project tab runs Claude Code on this computer, under the
// user's own login, in the project folder. Claude may read the project and
// write only proposals; the user decides on them on the page.

const (
	inboxDir     = "inbox"
	chatTimeout  = 15 * time.Minute
	maxUpload    = 25 << 20
	maxGuarded   = 64 << 20 // bytes of rule files kept in memory during a chat
	chatMaxInput = 20000
)

var (
	chatModels  = map[string]bool{"sonnet": true, "opus": true, "haiku": true}
	sessionID   = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)
	uploadName  = regexp.MustCompile(`[^\p{L}\p{N}._ ()-]+`)
	chatRunning sync.Map // project dir -> true while a chat runs there
)

const chatPrompt = `You are the rules assistant on the sap-connect management page, for the project in %s.
The user keeps the project's rules there: naming rules (.sap/naming.yaml), guidance (.sap/rules.md, .sap/docs.md), project skills (.claude/skills/<name>/SKILL.md) and templates (.sap/templates/). Past decisions are in .sap/history.md; do not propose again what the user declined unless asked. Files the user attaches are in .sap/inbox/ (an Excel file x.xlsx comes with x.xlsx.txt, the list of its sheets and how to read them, and one Markdown file per sheet in x.xlsx.sheets/: read the list, then the sheets you need, and say so when what you rely on is marked there as not certain).

You can read the project and write files only in .sap/proposals/. Every other write is refused: do not try one. To change a rule, a skill or a template, write one small YAML proposal per change, in .sap/proposals/<short-name>.yaml; the user accepts or declines it on the page, so never say a change is made. A proposal has "title" (in the user's language), an optional "reason", and exactly one of:

naming:            # adds the naming rule, or replaces the one for this type
  scope: <a scope id from naming.yaml>
  type: DDLS       # four-character object type
  pattern: "^ZI_.*_VH$"   # Go regexp; {variables} of naming.yaml allowed. Or same_as: DDLS instead
  example: ZI_PLANT_VH    # required with pattern, must match it
  source: "..."    # optional, and note: "..."
exception: {scope: <id>, name: ZCL_OLD}   # keep this existing name as it is
text:              # in rules.md or docs.md
  file: rules.md
  section: <heading without its number>   # new text goes at the end of it
  new: "- One short rule."
  # or old: "exact text that occurs once" with new (replace) or without (remove)
skill:             # creates or replaces .claude/skills/<name>/SKILL.md
  name: lower-case-name
  content: |
    ---
    name: lower-case-name
    description: When Claude should use this skill.
    ---
    The steps.
template:          # creates or replaces .sap/templates/<name>
  name: file-name.ext
  content: |       # a text file, or instead:
  copy_from: .sap/inbox/file.xlsx   # copy a file of the project as it is

Reply in the language of the user (Vietnamese unless they write otherwise), short and plain. Before proposing, read the files concerned and say what is there now; give a concrete example. Put Japanese labels with their Vietnamese meaning. If something is unclear, ask instead of guessing.`

func claudePath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("VSP_CLAUDE")); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		name := "claude"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		p := filepath.Join(home, ".local", "bin", name)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Claude Code (claude) was not found on this computer; install it or set VSP_CLAUDE to its path")
}

// chatEnv is the page's environment without what marks a running Claude
// session or carries SAP logons, so the chat starts as a session of its own.
func chatEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		u := strings.ToUpper(k)
		if u == "CLAUDECODE" || u == "CLAUDE_PID" || u == "AI_AGENT" || strings.HasPrefix(u, "SAP_") ||
			(strings.HasPrefix(u, "CLAUDE_") && u != "CLAUDE_CODE_GIT_BASH_PATH" && u != "CLAUDE_CONFIG_DIR") {
			continue
		}
		env = append(env, e)
	}
	return env
}

func chatArgs(model, session, project string) []string {
	a := []string{"-p", "--output-format", "stream-json", "--verbose", "--model", model,
		"--tools", "Read,Glob,Grep,Write",
		"--allowedTools", "Read", "Glob", "Grep", "Edit(.sap/proposals/**)", // Edit rules cover Write
		"--permission-mode", "dontAsk", "--strict-mcp-config",
		"--append-system-prompt", fmt.Sprintf(chatPrompt, project)}
	if session != "" {
		a = append(a, "--resume", session)
	}
	return a
}

// --- the files a chat must not change ---------------------------------------

type guardFile struct {
	sum  [32]byte
	data []byte
}

// guardedFiles are the project's rule files, skills and templates.
func guardedFiles(dir string) (map[string]guardFile, error) {
	out := map[string]guardFile{}
	total := 0
	add := func(p string) error {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if total += len(b); total > maxGuarded {
			return errors.New("the rule files are too large to protect during a chat")
		}
		out[p] = guardFile{sha256.Sum256(b), b}
		return nil
	}
	for _, f := range append([]string{"naming.yaml", historyFile}, guidanceFiles...) {
		if err := add(filepath.Join(dir, rulesDir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	for _, root := range []string{filepath.Join(dir, ".claude", "skills"), filepath.Join(dir, rulesDir, templatesDir)} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return filepath.SkipDir
			}
			if err != nil || d.IsDir() {
				return err
			}
			return add(p)
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// restoreGuarded puts back what changed since before, and names it.
func restoreGuarded(dir string, before map[string]guardFile) []string {
	after, err := guardedFiles(dir)
	if err != nil {
		return []string{err.Error()}
	}
	var changed []string
	rel := func(p string) string { r, _ := filepath.Rel(dir, p); return filepath.ToSlash(r) }
	for p, g := range before {
		if a, ok := after[p]; !ok || a.sum != g.sum {
			changed = append(changed, rel(p))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = writeRules(p, g.data)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			changed = append(changed, rel(p))
			_ = os.Remove(p)
		}
	}
	return changed
}

// --- the stream to the page --------------------------------------------------

// chatEvent is one line of the answer to the page.
type chatEvent struct {
	T     string    `json:"t"` // session, text, tool, denied, guard, step, sheet, done, error
	Text  string    `json:"text,omitempty"`
	Name  string    `json:"name,omitempty"`
	Files []string  `json:"files,omitempty"`
	Cost  float64   `json:"cost,omitempty"`
	Usage *tokenSum `json:"usage,omitempty"`
	Model string    `json:"model,omitempty"`
}

type streamLine struct {
	Type      string  `json:"type"`
	Subtype   string  `json:"subtype"`
	SessionID string  `json:"session_id"`
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	Cost      float64 `json:"total_cost_usd"`
	Model     string  `json:"model"`
	ModelUse  map[string]struct {
		In         int64   `json:"inputTokens"`
		Out        int64   `json:"outputTokens"`
		CacheRead  int64   `json:"cacheReadInputTokens"`
		CacheWrite int64   `json:"cacheCreationInputTokens"`
		Cost       float64 `json:"costUSD"`
	} `json:"modelUsage"`
	Message struct {
		Content []struct {
			Type    string          `json:"type"`
			Text    string          `json:"text"`
			Name    string          `json:"name"`
			ID      string          `json:"id"`
			Input   json.RawMessage `json:"input"`
			IsError bool            `json:"is_error"`
			UseID   string          `json:"tool_use_id"`
			Content json.RawMessage `json:"content"`
		} `json:"content"`
	} `json:"message"`
}

// toolDetail is what a tool call works on, for the page: a path in the
// project, a search pattern.
func toolDetail(dir string, in json.RawMessage) string {
	var a map[string]any
	_ = json.Unmarshal(in, &a)
	for _, k := range []string{"file_path", "path", "pattern"} {
		if s, _ := a[k].(string); s != "" {
			if r, err := filepath.Rel(dir, s); err == nil && !strings.HasPrefix(r, "..") && filepath.IsAbs(s) {
				s = r
			}
			return filepath.ToSlash(s)
		}
	}
	return ""
}

func (u *UI) chat(w http.ResponseWriter, r *http.Request) {
	dir, err := knownProject(r.URL.Query().Get("dir"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	var req struct {
		Message string `json:"message"`
		Session string `json:"session"`
		Model   string `json:"model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	switch {
	case req.Message == "" || len(req.Message) > chatMaxInput:
		fail(w, http.StatusBadRequest, errors.New("the message is empty or too long"))
		return
	case !chatModels[req.Model]:
		fail(w, http.StatusBadRequest, errors.New("model must be sonnet, opus or haiku"))
		return
	case req.Session != "" && !sessionID.MatchString(req.Session):
		fail(w, http.StatusBadRequest, errors.New("bad session"))
		return
	}
	exe, err := claudePath()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if _, busy := chatRunning.LoadOrStore(dir, true); busy {
		fail(w, http.StatusConflict, errors.New("Claude is still answering in this project"))
		return
	}
	defer chatRunning.Delete(dir)
	before, err := guardedFiles(dir)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := os.MkdirAll(filepath.Join(dir, rulesDir, proposalsDir), 0o755); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), chatTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, chatArgs(req.Model, req.Session, dir)...)
	cmd.Dir, cmd.Env = dir, chatEnv()
	cmd.Stdin = strings.NewReader(req.Message)
	var stderr tailBuffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	flusher, _ := w.(http.Flusher)
	send := func(e chatEvent) {
		_ = enc.Encode(e)
		if flusher != nil {
			flusher.Flush()
		}
	}
	tools := map[string]string{}
	done := false
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var l streamLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch l.Type {
		case "system":
			if l.Subtype == "init" && l.SessionID != "" {
				rememberChatSession(l.SessionID)
				send(chatEvent{T: "session", Text: l.SessionID, Model: l.Model})
			}
		case "assistant":
			for _, c := range l.Message.Content {
				switch c.Type {
				case "text":
					if strings.TrimSpace(c.Text) != "" {
						send(chatEvent{T: "text", Text: c.Text})
					}
				case "tool_use":
					d := toolDetail(dir, c.Input)
					tools[c.ID] = c.Name + " " + d
					send(chatEvent{T: "tool", Name: c.Name, Text: d})
				}
			}
		case "user":
			for _, c := range l.Message.Content {
				if c.Type == "tool_result" && c.IsError {
					send(chatEvent{T: "denied", Name: tools[c.UseID], Text: resultReason(c.Content)})
				}
			}
		case "result":
			done = true
			e := chatEvent{T: "done", Cost: l.Cost, Usage: &tokenSum{Cost: l.Cost}}
			var names []string
			for name, m := range l.ModelUse {
				e.Usage.In += m.In
				e.Usage.Out += m.Out
				e.Usage.CacheRead += m.CacheRead
				e.Usage.CacheWrite += m.CacheWrite
				names = append(names, name)
			}
			sort.Strings(names)
			e.Model = strings.Join(names, ", ")
			if l.IsError {
				e.T, e.Text = "error", l.Result
			}
			send(e)
		}
	}
	werr := cmd.Wait()
	if changed := restoreGuarded(dir, before); len(changed) > 0 {
		send(chatEvent{T: "guard", Files: changed})
	}
	if !done {
		msg := strings.TrimSpace(stderr.String())
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			msg = "Claude took too long and was stopped"
		case r.Context().Err() != nil:
			msg = "stopped"
		case msg == "" && werr != nil:
			msg = werr.Error()
		}
		send(chatEvent{T: "error", Text: msg})
	}
}

// resultReason is the first line of a failed tool call's answer.
func resultReason(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		var parts []struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &parts)
		for _, p := range parts {
			s += p.Text
		}
	}
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "<tool_use_error>"))
	s, _, _ = strings.Cut(s, "\n")
	if strings.Contains(s, "don't ask mode") || strings.Contains(strings.ToLower(s), "permission") {
		return "denied"
	}
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// tailBuffer keeps the end of a stream.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(t.b) }

// --- attachments --------------------------------------------------------------

// upload saves a file the user attaches into .sap/inbox; an Excel workbook
// comes with text for Claude to read (xlsxbook.go).
func (u *UI) upload(w http.ResponseWriter, r *http.Request) {
	dir, err := knownProject(r.URL.Query().Get("dir"))
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	name := strings.Trim(uploadName.ReplaceAllString(filepath.Base(r.URL.Query().Get("name")), "_"), " .")
	if name == "" || len(name) > 120 {
		fail(w, http.StatusBadRequest, errors.New("bad file name"))
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Errorf("the file is too large (at most %d MB)", maxUpload>>20))
		return
	}
	in := filepath.Join(dir, rulesDir, inboxDir)
	if err := os.MkdirAll(in, 0o755); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if err := os.WriteFile(filepath.Join(in, name), data, 0o644); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	res := struct {
		Path    string   `json:"path"`
		Text    string   `json:"text,omitempty"`
		Warning string   `json:"warning,omitempty"`
		Sheets  int      `json:"sheets,omitempty"`
		Check   []string `json:"check,omitempty"` // sheets worth comparing with their picture
	}{Path: rulesDir + "/" + inboxDir + "/" + name}
	if isWorkbook(name) {
		full := filepath.Join(in, name)
		docs, err := writeWorkbookText(full)
		if err != nil {
			_, _ = removeWorkbookText(full) // no stale copy of an earlier upload
			res.Warning = "the cells could not be read: " + err.Error()
		} else {
			res.Text, res.Sheets, res.Check = res.Path+".txt", len(docs), doubtfulSheets(docs)
		}
	}
	writeJSON(w, res)
}
