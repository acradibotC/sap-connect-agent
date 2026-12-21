package hub

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Token use of a project, read from the transcripts Claude Code keeps for
// every session it ran in the project's folder or a folder below it. Costs are
// estimates at the API's list prices: on a Claude plan the tokens count
// against the plan's limits and are not billed one by one.

// tokenSum counts tokens and their estimated cost.
type tokenSum struct {
	In         int64   `json:"in"`
	Out        int64   `json:"out"`
	CacheRead  int64   `json:"cacheRead"`
	CacheWrite int64   `json:"cacheWrite"`
	Cost       float64 `json:"cost"`
	// Unpriced counts tokens of models missing from the price list.
	Unpriced int64 `json:"unpriced,omitempty"`
}

func (t *tokenSum) add(o tokenSum) {
	t.In += o.In
	t.Out += o.Out
	t.CacheRead += o.CacheRead
	t.CacheWrite += o.CacheWrite
	t.Cost += o.Cost
	t.Unpriced += o.Unpriced
}

func (t tokenSum) total() int64 { return t.In + t.Out + t.CacheRead + t.CacheWrite }

// price is US dollars per million tokens. A cache write costs 1.25 times the
// input price for five minutes and twice the input price for an hour.
type price struct{ in, out, read float64 }

// prices are the Claude API list prices of 2026-11; the longest matching
// prefix of a model id wins.
var prices = map[string]price{
	"claude-fable-5-2":  {8, 40, 0.2},
	"claude-mythos-5-2": {8, 40, 0.2},
	"claude-fable-5-1":  {10, 50, 1},
	"claude-mythos-5-1": {10, 50, 1},
	"claude-fable-5":    {10, 50, 1},
	"claude-opus-5-5":   {4, 20, 0.2},
	"claude-opus-5":     {5, 25, 0.5},
	"claude-opus-4-8":   {5, 25, 0.5},
	"claude-opus-4-7":   {5, 25, 0.5},
	"claude-opus-4-6":   {5, 25, 0.5},
	"claude-sonnet-5-5": {2, 10, 0.1},
	"claude-sonnet-5":   {2, 10, 0.2},
	"claude-sonnet-4-6": {3, 15, 0.3},
	"claude-haiku-5-5":  {0.1, 0.5, 0.01},
	"claude-haiku-4-5":  {1, 5, 0.1},
}

func priceOf(model string) (price, bool) {
	best, found := "", false
	for k := range prices {
		if strings.HasPrefix(model, k) && len(k) > len(best) {
			best, found = k, true
		}
	}
	return prices[best], found
}

// usageLine is the part of a transcript line this file reads.
type usageLine struct {
	Type        string `json:"type"`
	SessionID   string `json:"sessionId"`
	Timestamp   string `json:"timestamp"`
	CWD         string `json:"cwd"`
	Entrypoint  string `json:"entrypoint"`
	CustomTitle string `json:"customTitle"`
	Message     struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage struct {
			In            int64 `json:"input_tokens"`
			Out           int64 `json:"output_tokens"`
			CacheRead     int64 `json:"cache_read_input_tokens"`
			CacheWrite    int64 `json:"cache_creation_input_tokens"`
			CacheCreation struct {
				FiveMin int64 `json:"ephemeral_5m_input_tokens"`
				OneHour int64 `json:"ephemeral_1h_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

func (l *usageLine) sum() tokenSum {
	u := l.Message.Usage
	t := tokenSum{In: u.In, Out: u.Out, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}
	p, ok := priceOf(l.Message.Model)
	if !ok {
		t.Unpriced = t.total()
		return t
	}
	hour := u.CacheCreation.OneHour
	five := u.CacheWrite - hour // a write without the split is priced as five minutes
	if five < 0 {
		five = 0
	}
	t.Cost = (float64(u.In)*p.in + float64(u.Out)*p.out + float64(u.CacheRead)*p.read +
		float64(five)*p.in*1.25 + float64(hour)*p.in*2) / 1e6
	return t
}

// msgUse is one model reply. A transcript writes a reply on several lines as
// it streams, and a session started from another copies its replies, so a
// reply is counted once, by id, at its final size, for the session that
// produced it (the sessionId on its line).
type msgUse struct {
	at      time.Time
	model   string
	session string
	sum     tokenSum
}

// fileUsage is what one transcript holds.
type fileUsage struct {
	cwd     string
	titles  map[string]string // by session
	entries map[string]string // by session
	msgs    map[string]msgUse
}

type cachedFile struct {
	size int64
	mod  time.Time
	u    *fileUsage
}

var (
	usageMu    sync.Mutex
	usageCache = map[string]cachedFile{}
)

func claudeDir() (string, error) {
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		return d, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".claude"), nil
}

// transcriptDirName is how Claude Code names a folder's transcript folder:
// every character other than a letter or a digit becomes "-".
func transcriptDirName(dir string) string {
	b := []byte(filepath.Clean(dir))
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b[i] = '-'
		}
	}
	return string(b)
}

func readTranscript(path, session string) (*fileUsage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	u := &fileUsage{titles: map[string]string{}, entries: map[string]string{}, msgs: map[string]msgUse{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 256<<20)
	for sc.Scan() {
		b := sc.Bytes()
		if !bytes.Contains(b, []byte(`"type":"assistant"`)) && !bytes.Contains(b, []byte(`"customTitle"`)) && (u.cwd != "" || !bytes.Contains(b, []byte(`"cwd"`))) {
			continue
		}
		var l usageLine
		if json.Unmarshal(b, &l) != nil {
			continue
		}
		sid := l.SessionID
		if sid == "" {
			sid = session
		}
		if u.cwd == "" && l.CWD != "" {
			u.cwd = l.CWD
		}
		if l.Entrypoint != "" && u.entries[sid] == "" {
			u.entries[sid] = l.Entrypoint
		}
		if l.Type == "custom-title" && l.CustomTitle != "" {
			u.titles[sid] = l.CustomTitle
		}
		if l.Type != "assistant" || l.Message.ID == "" || l.Message.Model == "" || l.Message.Model == "<synthetic>" {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil {
			continue
		}
		s := l.sum()
		if old, ok := u.msgs[l.Message.ID]; ok && s.total() < old.sum.total() {
			continue
		}
		u.msgs[l.Message.ID] = msgUse{ts.Local(), l.Message.Model, sid, s}
	}
	return u, sc.Err()
}

// transcripts lists the transcript files of a project folder and the folders
// below it: <session>.jsonl and <session>/subagents/*.jsonl.
func transcripts(dir string) (map[string]string, error) {
	cd, err := claudeDir()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(cd, "projects")
	name := transcriptDirName(dir)
	tops, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{} // path -> session
	for _, t := range tops {
		if !t.IsDir() || (!strings.EqualFold(t.Name(), name) && !strings.HasPrefix(strings.ToLower(t.Name()), strings.ToLower(name)+"-")) {
			continue
		}
		base := filepath.Join(root, t.Name())
		_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".jsonl") {
				return nil
			}
			rel, _ := filepath.Rel(base, p)
			parts := strings.Split(filepath.ToSlash(rel), "/")
			switch {
			case len(parts) == 1:
				out[p] = strings.TrimSuffix(parts[0], ".jsonl")
			case len(parts) == 3 && parts[1] == "subagents":
				out[p] = parts[0]
			}
			return nil
		})
	}
	return out, nil
}

type usageSession struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Source string   `json:"source"`
	First  string   `json:"first"`
	Last   string   `json:"last"`
	Models []string `json:"models"`
	tokenSum
	last time.Time
}

type usageModel struct {
	Model string `json:"model"`
	tokenSum
}

type usageDay struct {
	Day string `json:"day"`
	tokenSum
}

type usageView struct {
	Days     int            `json:"days"`
	Total    tokenSum       `json:"total"`
	Models   []usageModel   `json:"models"`
	ByDay    []usageDay     `json:"byDay"`
	Sessions []usageSession `json:"sessions"`
	Count    int            `json:"sessionCount"`
	Files    int            `json:"files"`
	Scanned  string         `json:"scanned"`
}

// ProjectUsage sums the token use of a project over the last days (0: all).
func ProjectUsage(dir string, days int) (usageView, error) {
	files, err := transcripts(dir)
	if err != nil {
		return usageView{}, err
	}
	pageSessions := loadChatSessions()
	v := usageView{Days: days, Models: []usageModel{}, ByDay: []usageDay{}, Sessions: []usageSession{}, Files: len(files)}
	from := ""
	if days > 0 {
		from = time.Now().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	}
	sessions := map[string]*usageSession{}
	models := map[string]*tokenSum{}
	byDay := map[string]*tokenSum{}
	titles, entries := map[string]string{}, map[string]string{}
	replies := map[string]msgUse{}
	for path, session := range files {
		u, err := cachedTranscript(path, session)
		if err != nil || u.cwd == "" || !within(u.cwd, dir) {
			continue
		}
		for s, x := range u.titles {
			titles[s] = x
		}
		for s, x := range u.entries {
			if entries[s] == "" {
				entries[s] = x
			}
		}
		for id, m := range u.msgs {
			if o, ok := replies[id]; ok && o.sum.total() >= m.sum.total() {
				continue
			}
			replies[id] = m
		}
	}
	for _, m := range replies {
		day := m.at.Format("2006-01-02")
		if day < from {
			continue
		}
		s := sessions[m.session]
		if s == nil {
			s = &usageSession{ID: m.session, Title: titles[m.session], Source: sourceName(entries[m.session], pageSessions[m.session])}
			sessions[m.session] = s
		}
		s.add(m.sum)
		if !contains(s.Models, m.model) {
			s.Models = append(s.Models, m.model)
		}
		if s.First == "" || day < s.First {
			s.First = day
		}
		if m.at.After(s.last) {
			s.last = m.at
		}
		if models[m.model] == nil {
			models[m.model] = &tokenSum{}
		}
		models[m.model].add(m.sum)
		if byDay[day] == nil {
			byDay[day] = &tokenSum{}
		}
		byDay[day].add(m.sum)
		v.Total.add(m.sum)
	}
	for _, s := range sessions {
		if s.total() == 0 {
			continue
		}
		if s.Source == "" {
			s.Source = "Phiên phụ"
		}
		sort.Strings(s.Models)
		s.Last = s.last.Format("2006-01-02 15:04")
		v.Sessions = append(v.Sessions, *s)
	}
	sort.Slice(v.Sessions, func(i, j int) bool { return v.Sessions[i].Last > v.Sessions[j].Last })
	v.Count = len(v.Sessions)
	if len(v.Sessions) > 200 {
		v.Sessions = v.Sessions[:200]
	}
	for m, t := range models {
		v.Models = append(v.Models, usageModel{m, *t})
	}
	sort.Slice(v.Models, func(i, j int) bool { return v.Models[i].Cost > v.Models[j].Cost })
	for d, t := range byDay {
		v.ByDay = append(v.ByDay, usageDay{d, *t})
	}
	sort.Slice(v.ByDay, func(i, j int) bool { return v.ByDay[i].Day < v.ByDay[j].Day })
	v.Scanned = time.Now().Format("2006-01-02 15:04")
	return v, nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func sourceName(entry string, page bool) string {
	switch {
	case page:
		return "Khung chat trang này"
	case entry == "claude-desktop":
		return "Claude app"
	case entry == "cli":
		return "Terminal"
	case strings.HasPrefix(entry, "sdk"):
		return "Không giao diện"
	case entry == "":
		return "Khác"
	}
	return entry
}

func cachedTranscript(path, session string) (*fileUsage, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	usageMu.Lock()
	c, ok := usageCache[path]
	usageMu.Unlock()
	if ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
		return c.u, nil
	}
	u, err := readTranscript(path, session)
	if err != nil {
		return nil, err
	}
	usageMu.Lock()
	usageCache[path] = cachedFile{st.Size(), st.ModTime(), u}
	usageMu.Unlock()
	return u, nil
}

// --- sessions started from the page's chat ------------------------------------

func chatSessionsPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "chat-sessions.json"), nil
}

var chatSessionsMu sync.Mutex

func loadChatSessions() map[string]bool {
	out := map[string]bool{}
	p, err := chatSessionsPath()
	if err != nil {
		return out
	}
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func rememberChatSession(id string) {
	if id == "" {
		return
	}
	chatSessionsMu.Lock()
	defer chatSessionsMu.Unlock()
	m := loadChatSessions()
	if m[id] {
		return
	}
	m[id] = true
	if p, err := chatSessionsPath(); err == nil {
		_ = writeFileAtomic(p, m)
	}
}

func usageDays(s string) (int, error) {
	if s == "" || s == "all" {
		return 0, nil
	}
	var d int
	if _, err := fmt.Sscan(s, &d); err != nil || d < 1 || d > 3660 {
		return 0, errors.New("days must be a number of days or all")
	}
	return d, nil
}
