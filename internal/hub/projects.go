package hub

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// A project keeps its rules in <folder>/.sap: naming.yaml, the guidance files
// and, in proposals/, the changes Claude suggests. A proposal takes effect
// only when the user accepts it on the management page.
const (
	rulesDir     = ".sap"
	proposalsDir = "proposals"
	historyFile  = "history.md"
	templatesDir = "templates"
)

var guidanceFiles = []string{"rules.md", "docs.md"}

// projectMu keeps two clicks on the page from editing one file at a time.
var projectMu sync.Mutex

// ProjectInfo is a folder on the page's project list.
type ProjectInfo struct {
	Dir      string `json:"dir"`
	Name     string `json:"name"`
	HasRules bool   `json:"hasRules"`
}

func projectsPath() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "projects.json"), nil
}

func hasRules(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, rulesDir))
	return err == nil && st.IsDir()
}

func loadProjectDirs() ([]string, error) {
	p, err := projectsPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var dirs []string
	if err := json.Unmarshal(b, &dirs); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return dirs, nil
}

func sameDir(a, b string) bool { return within(a, b) && within(b, a) }

// AddProject puts a folder on the list of the page.
func AddProject(dir string) (string, error) {
	dir = strings.Trim(strings.TrimSpace(dir), `"`)
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%q is not a full folder path", dir)
	}
	dir = filepath.Clean(dir)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", fmt.Errorf("there is no folder %s", dir)
	}
	projectMu.Lock()
	defer projectMu.Unlock()
	dirs, err := loadProjectDirs()
	if err != nil {
		return "", err
	}
	for _, d := range dirs {
		if sameDir(d, dir) {
			return d, nil
		}
	}
	p, err := projectsPath()
	if err != nil {
		return "", err
	}
	return dir, writeFileAtomic(p, append(dirs, dir))
}

// RemoveProject takes a folder off the list. Its files stay.
func RemoveProject(dir string) error {
	projectMu.Lock()
	defer projectMu.Unlock()
	dirs, err := loadProjectDirs()
	if err != nil {
		return err
	}
	keep := []string{}
	for _, d := range dirs {
		if !sameDir(d, dir) {
			keep = append(keep, d)
		}
	}
	p, err := projectsPath()
	if err != nil {
		return err
	}
	return writeFileAtomic(p, keep)
}

// rememberProject lists the folder that holds the rules for dir, if any, so
// the page shows the project Claude is working in.
func rememberProject(dir string) {
	for dir != "" {
		if hasRules(dir) {
			_, _ = AddProject(dir)
			return
		}
		up := filepath.Dir(dir)
		if up == dir {
			return
		}
		dir = up
	}
}

// Projects lists the folders of the page.
func Projects() ([]ProjectInfo, error) {
	dirs, err := loadProjectDirs()
	if err != nil {
		return nil, err
	}
	out := []ProjectInfo{}
	for _, d := range dirs {
		out = append(out, ProjectInfo{Dir: d, Name: filepath.Base(d), HasRules: hasRules(d)})
	}
	return out, nil
}

// knownProject refuses folders that are not on the list, so the page reads
// and writes only where the user pointed it.
func knownProject(dir string) (string, error) {
	dirs, err := loadProjectDirs()
	if err != nil {
		return "", err
	}
	for _, d := range dirs {
		if dir != "" && sameDir(d, dir) {
			return d, nil
		}
	}
	return "", fmt.Errorf("%q is not on the project list", dir)
}

// --- reading -----------------------------------------------------------------

type guidanceItem struct {
	Kind string `json:"kind"` // li, p, row, code
	Text string `json:"text"`
}

type guidanceSection struct {
	File  string         `json:"file"`
	Title string         `json:"title"`
	Items []guidanceItem `json:"items"`
}

var (
	headingLine   = regexp.MustCompile(`^#{2,} +(?:\d+\. +)?(.*?)\s*$`)
	tableRule     = regexp.MustCompile(`^\|[\s:|-]+\|$`)
	skillName     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	templateName  = regexp.MustCompile(`^[\p{L}\p{N}_()-][\p{L}\p{N}._ ()-]{0,119}$`)
	proposalName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.ya?ml$`)
	objectType    = regexp.MustCompile(`^[A-Z0-9]{4}$`)
	objectName    = regexp.MustCompile(`^[A-Z0-9_/$]{1,40}$`)
	offMark       = regexp.MustCompile(`,\s*off:\s*true\s*(,|\})`)
	offFalse      = regexp.MustCompile(`,\s*off:\s*false\s*(,|\})`)
	flowRule      = regexp.MustCompile(`^\s*- \{.*\}\s*$`)
	proposalFence = "```"
)

func parseGuidance(file, text string) []guidanceSection {
	var out []guidanceSection
	inCode := false
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(l, proposalFence) {
			inCode = !inCode
			if inCode && len(out) > 0 {
				s := &out[len(out)-1]
				s.Items = append(s.Items, guidanceItem{Kind: "code"})
			}
			continue
		}
		if m := headingLine.FindStringSubmatch(l); m != nil && !inCode {
			out = append(out, guidanceSection{File: file, Title: m[1], Items: []guidanceItem{}})
			continue
		}
		if len(out) == 0 {
			continue
		}
		s := &out[len(out)-1]
		switch {
		case inCode:
			it := &s.Items[len(s.Items)-1]
			if it.Text != "" {
				it.Text += "\n"
			}
			it.Text += l
		case strings.TrimSpace(l) == "" || tableRule.MatchString(l):
		case strings.HasPrefix(l, "- "):
			s.Items = append(s.Items, guidanceItem{"li", l[2:]})
		case strings.HasPrefix(l, "|"):
			cells := strings.Split(strings.Trim(strings.TrimSpace(l), "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			s.Items = append(s.Items, guidanceItem{"row", strings.Join(cells, " · ")})
		default:
			s.Items = append(s.Items, guidanceItem{"p", strings.TrimSpace(l)})
		}
	}
	return out
}

type scopeView struct {
	ID         string       `json:"id"`
	Title      string       `json:"title"`
	Packages   []string     `json:"packages"`
	Default    bool         `json:"default"`
	Rules      []namingRule `json:"rules"`
	Exceptions []string     `json:"exceptions"`
}

type projectView struct {
	ProjectInfo
	Status    string            `json:"status,omitempty"`
	Approved  string            `json:"approved,omitempty"`
	Systems   []string          `json:"systems"`
	Scopes    []scopeView       `json:"scopes"`
	Problem   string            `json:"problem,omitempty"`
	Guidance  []guidanceSection `json:"guidance"`
	Proposals []proposalView    `json:"proposals"`
	Skills    []skillView       `json:"skills"`
	Templates []templateView    `json:"templates"`
	History   []string          `json:"history"`
}

type skillView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

type templateView struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	Old      int    `json:"old"`
	Kind     string `json:"kind,omitempty"`
	Noted    int    `json:"noted,omitempty"` // sheets with a note
	Excel    bool   `json:"excel,omitempty"`
}

var frontDescription = regexp.MustCompile(`(?m)^description:\s*(.+)$`)

func readNaming(dir string) (*Naming, []byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(NamingFile)))
	if err != nil {
		return nil, nil, err
	}
	var n Naming
	if err := yaml.Unmarshal(b, &n); err != nil {
		return nil, b, err
	}
	return &n, b, nil
}

func viewProject(dir string) projectView {
	v := projectView{ProjectInfo: ProjectInfo{Dir: dir, Name: filepath.Base(dir), HasRules: hasRules(dir)},
		Systems: []string{}, Scopes: []scopeView{}, Guidance: []guidanceSection{}, Proposals: []proposalView{},
		Skills: []skillView{}, Templates: []templateView{}, History: []string{}}
	n, _, err := readNaming(dir)
	switch {
	case err == nil:
		v.Status, v.Approved = n.Status, n.Approved
		v.Systems = append(v.Systems, n.Systems...)
		for id, s := range n.Scopes {
			v.Scopes = append(v.Scopes, scopeView{ID: id, Title: s.Title, Packages: append([]string{}, s.Packages...), Default: id == n.Default,
				Rules: append([]namingRule{}, s.Rules...), Exceptions: append([]string{}, s.Exceptions...)})
		}
		sort.Slice(v.Scopes, func(i, j int) bool {
			a, b := v.Scopes[i], v.Scopes[j]
			if a.Default != b.Default {
				return a.Default
			}
			return a.ID < b.ID
		})
		if err := n.validate(); err != nil {
			v.Problem = err.Error()
		}
	case !errors.Is(err, os.ErrNotExist):
		v.Problem = NamingFile + ": " + err.Error()
	}
	for _, f := range guidanceFiles {
		if b, err := os.ReadFile(filepath.Join(dir, rulesDir, f)); err == nil {
			v.Guidance = append(v.Guidance, parseGuidance(f, string(b))...)
		}
	}
	skills, _ := os.ReadDir(filepath.Join(dir, ".claude", "skills"))
	for _, e := range skills {
		if b, err := os.ReadFile(filepath.Join(dir, ".claude", "skills", e.Name(), "SKILL.md")); err == nil && e.IsDir() {
			s := skillView{Name: e.Name(), Content: string(b)}
			if m := frontDescription.FindStringSubmatch(s.Content); m != nil {
				s.Description = strings.Trim(strings.TrimSpace(m[1]), "\"'")
			}
			v.Skills = append(v.Skills, s)
		}
	}
	tdir := filepath.Join(dir, rulesDir, templatesDir)
	olds, _ := os.ReadDir(filepath.Join(tdir, ".old"))
	tpls, _ := os.ReadDir(tdir)
	for _, e := range tpls {
		if info, err := e.Info(); err == nil && !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			if base, ok := strings.CutSuffix(e.Name(), notesSuffix); ok { // the notes on a template
				if _, err := os.Stat(filepath.Join(tdir, base)); err == nil {
					continue
				}
			}
			t := templateView{Name: e.Name(), Size: info.Size(), Modified: info.ModTime().Format("2006-01-02 15:04")}
			t.Excel = isWorkbook(e.Name())
			if n, ok, err := readTemplateNotes(filepath.Join(tdir, e.Name())); ok && err == nil {
				t.Kind, t.Noted = n.Kind, len(n.Sheets)
			}
			for _, o := range olds {
				if strings.HasPrefix(o.Name(), e.Name()+".") {
					t.Old++
				}
			}
			v.Templates = append(v.Templates, t)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, rulesDir, historyFile)); err == nil {
		for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
			if strings.HasPrefix(l, "- ") {
				v.History = append([]string{l[2:]}, v.History...)
			}
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, rulesDir, proposalsDir))
	for _, e := range entries {
		if !e.IsDir() && proposalName.MatchString(e.Name()) {
			v.Proposals = append(v.Proposals, viewProposal(dir, e.Name()))
		}
	}
	return v
}

// --- proposals ---------------------------------------------------------------

// Proposal is one suggested change: exactly one of Naming, Exception and Text.
type Proposal struct {
	Title  string `yaml:"title" json:"title"`
	Reason string `yaml:"reason" json:"reason,omitempty"`
	Naming *struct {
		Scope      string `yaml:"scope" json:"scope"`
		namingRule `yaml:",inline"`
	} `yaml:"naming" json:"naming,omitempty"`
	Exception *struct {
		Scope string `yaml:"scope" json:"scope"`
		Name  string `yaml:"name" json:"name"`
	} `yaml:"exception" json:"exception,omitempty"`
	Skill *struct {
		Name    string `yaml:"name" json:"name"`
		Content string `yaml:"content" json:"content"`
	} `yaml:"skill" json:"skill,omitempty"`
	Template *struct {
		Name     string `yaml:"name" json:"name"`
		Content  string `yaml:"content" json:"content,omitempty"`
		CopyFrom string `yaml:"copy_from" json:"copyFrom,omitempty"`
	} `yaml:"template" json:"template,omitempty"`
	Text *struct {
		File    string `yaml:"file" json:"file"`
		Section string `yaml:"section" json:"section,omitempty"`
		Old     string `yaml:"old" json:"old,omitempty"`
		New     string `yaml:"new" json:"new,omitempty"`
	} `yaml:"text" json:"text,omitempty"`
}

type proposalView struct {
	ID string `json:"id"`
	// Hash names the content the user saw; accepting needs the same one.
	Hash string `json:"hash"`
	Proposal
	Current *namingRule `json:"current,omitempty"` // the rule a naming proposal replaces
	// Replaces says a skill or template proposal overwrites a file.
	Replaces bool   `json:"replaces,omitempty"`
	Size     int64  `json:"size,omitempty"` // of the file a template copies
	Problem  string `json:"problem,omitempty"`
}

func loadProposal(dir, id string) (*Proposal, string, error) {
	if !proposalName.MatchString(id) {
		return nil, "", fmt.Errorf("bad proposal name %q", id)
	}
	b, err := os.ReadFile(filepath.Join(dir, rulesDir, proposalsDir, id))
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	hash := hex.EncodeToString(sum[:])
	var p Proposal
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(true)
	if err := d.Decode(&p); err != nil {
		return nil, hash, err
	}
	return &p, hash, nil
}

func viewProposal(dir, id string) proposalView {
	v := proposalView{ID: id}
	p, hash, err := loadProposal(dir, id)
	v.Hash = hash
	if err != nil {
		v.Title, v.Problem = id, err.Error()
		return v
	}
	v.Proposal = *p
	if p.Naming != nil {
		if n, _, err := readNaming(dir); err == nil {
			for _, r := range n.Scopes[p.Naming.Scope].Rules {
				if r.Type == p.Naming.Type {
					v.Current = &r
					break
				}
			}
		}
	}
	file, b, err := p.apply(dir)
	if err != nil {
		v.Problem = err.Error()
	} else if p.Skill != nil || p.Template != nil {
		_, serr := os.Stat(file)
		v.Replaces, v.Size = serr == nil, int64(len(b))
	}
	return v
}

// apply works out the new content of the one file the proposal changes. It
// writes nothing.
func (p *Proposal) apply(dir string) (string, []byte, error) {
	kinds := 0
	for _, set := range []bool{p.Naming != nil, p.Exception != nil, p.Text != nil, p.Skill != nil, p.Template != nil} {
		if set {
			kinds++
		}
	}
	if kinds != 1 || strings.TrimSpace(p.Title) == "" {
		return "", nil, errors.New("a proposal needs a title and exactly one of naming, exception, text, skill and template")
	}
	switch {
	case p.Text != nil:
		return p.applyText(dir)
	case p.Skill != nil:
		return p.applySkill(dir)
	case p.Template != nil:
		return p.applyTemplate(dir)
	}
	file := filepath.Join(dir, filepath.FromSlash(NamingFile))
	_, b, err := readNaming(dir)
	if err != nil {
		return "", nil, err
	}
	if p.Naming != nil {
		b, err = setRule(b, p.Naming.Scope, p.Naming.namingRule)
	} else {
		b, err = addException(b, p.Exception.Scope, strings.ToUpper(strings.TrimSpace(p.Exception.Name)))
	}
	return file, b, err
}

func (p *Proposal) applyText(dir string) (string, []byte, error) {
	t := p.Text
	ok := false
	for _, f := range guidanceFiles {
		ok = ok || f == t.File
	}
	if !ok {
		return "", nil, fmt.Errorf("text.file must be one of %s", strings.Join(guidanceFiles, ", "))
	}
	file := filepath.Join(dir, rulesDir, t.File)
	b, err := os.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	src := string(b)
	crlf := strings.Contains(src, "\r\n")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	old, add := strings.TrimSpace(t.Old), strings.TrimSpace(strings.ReplaceAll(t.New, "\r\n", "\n"))
	switch {
	case old != "":
		if c := strings.Count(src, old); c != 1 {
			return "", nil, fmt.Errorf("text.old occurs %d times in %s; it must occur once", c, t.File)
		}
		if add == "" && strings.Contains(src, "- "+old+"\n") {
			old = "- " + old
		}
		if add == "" && strings.Contains(src, old+"\n") {
			old += "\n"
		}
		src = strings.Replace(src, old, add, 1)
	case add == "":
		return "", nil, errors.New("text needs new, old or both")
	default:
		if src, err = appendToSection(src, t.Section, add); err != nil {
			return "", nil, fmt.Errorf("%s: %w", t.File, err)
		}
	}
	if crlf {
		src = strings.ReplaceAll(src, "\n", "\r\n")
	}
	return file, []byte(src), nil
}

func (p *Proposal) applySkill(dir string) (string, []byte, error) {
	s := p.Skill
	if !skillName.MatchString(s.Name) {
		return "", nil, fmt.Errorf("skill.name %q: use lower-case letters, digits and -", s.Name)
	}
	c := strings.TrimLeft(s.Content, "\ufeff")
	if !strings.HasPrefix(c, "---") || !regexp.MustCompile(`(?m)^name:`).MatchString(c) || !frontDescription.MatchString(c) {
		return "", nil, errors.New("skill.content must start with --- and a front matter holding name and description")
	}
	return filepath.Join(dir, ".claude", "skills", s.Name, "SKILL.md"), []byte(c), nil
}

func (p *Proposal) applyTemplate(dir string) (string, []byte, error) {
	t := p.Template
	if !templateName.MatchString(t.Name) || strings.Contains(t.Name, "..") {
		return "", nil, fmt.Errorf("template.name %q is not a plain file name", t.Name)
	}
	file := filepath.Join(dir, rulesDir, templatesDir, t.Name)
	switch {
	case (t.Content == "") == (t.CopyFrom == ""):
		return "", nil, errors.New("template needs either content or copy_from")
	case t.Content != "":
		return file, []byte(t.Content), nil
	}
	src := filepath.Join(dir, filepath.FromSlash(t.CopyFrom))
	if filepath.IsAbs(t.CopyFrom) || !within(src, dir) {
		return "", nil, fmt.Errorf("template.copy_from %q is not a file of the project", t.CopyFrom)
	}
	if st, err := os.Stat(src); err != nil || !st.Mode().IsRegular() || st.Size() > maxUpload {
		return "", nil, fmt.Errorf("template.copy_from %q: no such file, or larger than %d MB", t.CopyFrom, maxUpload>>20)
	}
	b, err := os.ReadFile(src)
	return file, b, err
}

// appendToSection puts text at the end of the section with this title.
func appendToSection(src, title, text string) (string, error) {
	lines := strings.Split(src, "\n")
	start, end, inCode := -1, len(lines), false
	for i, l := range lines {
		if strings.HasPrefix(l, proposalFence) {
			inCode = !inCode
		}
		m := headingLine.FindStringSubmatch(l)
		if m == nil || inCode {
			continue
		}
		if start >= 0 {
			end = i
			break
		}
		if strings.EqualFold(m[1], strings.TrimSpace(title)) {
			start = i
		}
	}
	if start < 0 {
		return "", fmt.Errorf("there is no section %q", title)
	}
	last := end - 1
	for last > start && strings.TrimSpace(lines[last]) == "" {
		last--
	}
	add := []string{text}
	if !strings.HasPrefix(lines[last], "- ") || !strings.HasPrefix(text, "- ") {
		add = []string{"", text}
	}
	out := append([]string{}, lines[:last+1]...)
	out = append(out, add...)
	out = append(out, lines[last+1:]...)
	return strings.Join(out, "\n"), nil
}

// DecideProposal applies or drops a proposal and notes the decision.
func DecideProposal(dir, id, hash string, accept bool) error {
	projectMu.Lock()
	defer projectMu.Unlock()
	p, now, err := loadProposal(dir, id)
	if now == "" {
		return err
	}
	if now != hash {
		return errors.New("the proposal has changed since it was shown; look at it again")
	}
	title := id
	if err == nil {
		title = strings.Join(strings.Fields(p.Title), " ")
	}
	word := "Từ chối"
	if accept {
		if err != nil {
			return err
		}
		file, b, err := p.apply(dir)
		if err != nil {
			return err
		}
		if err := keepOld(dir, file); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := writeRules(file, b); err != nil {
			return err
		}
		word = "Duyệt"
	}
	if err := os.Remove(filepath.Join(dir, rulesDir, proposalsDir, id)); err != nil {
		return err
	}
	return note(dir, word+" đề xuất: "+title)
}

// keepOld moves a template that is about to be replaced into templates/.old.
func keepOld(dir, file string) error {
	tdir := filepath.Join(dir, rulesDir, templatesDir)
	if filepath.Dir(file) != tdir {
		return nil
	}
	if _, err := os.Stat(file); err != nil {
		return nil
	}
	old := filepath.Join(tdir, ".old")
	if err := os.MkdirAll(old, 0o755); err != nil {
		return err
	}
	to := filepath.Join(old, filepath.Base(file)+"."+time.Now().Format("20060102-150405"))
	for n, base := 2, to; ; n++ { // two in one second
		if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
			return os.Rename(file, to)
		}
		to = fmt.Sprintf("%s-%d", base, n)
	}
}

func note(dir, what string) error {
	p := filepath.Join(dir, rulesDir, historyFile)
	head := ""
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		head = "# Lịch sử quy tắc\n\n"
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s- %s · %s\n", head, time.Now().Format("2006-01-02 15:04"), what)
	return errors.Join(err, f.Close())
}

func writeRules(p string, b []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// --- editing naming.yaml in place ----------------------------------------------
//
// The file is edited line by line, not rewritten from the parsed form, so the
// user's comments and layout stay. A rule must therefore be one "- {...}" line.

func yamlChild(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func scopeNode(b []byte, scope string) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 1 {
		if s := yamlChild(yamlChild(doc.Content[0], "scopes"), scope); s != nil {
			return s, nil
		}
	}
	return nil, fmt.Errorf("there is no scope %q", scope)
}

// ruleLines gives the line index of each rule of the scope, by type.
func ruleLines(b []byte, scope string, lines []string) (map[string]int, int, error) {
	s, err := scopeNode(b, scope)
	if err != nil {
		return nil, 0, err
	}
	rules := yamlChild(s, "rules")
	if rules == nil || len(rules.Content) == 0 {
		return nil, 0, fmt.Errorf("scope %q has no rules", scope)
	}
	at, last := map[string]int{}, 0
	for _, r := range rules.Content {
		t := yamlChild(r, "type")
		i := r.Line - 1
		if t == nil || i >= len(lines) || !flowRule.MatchString(lines[i]) {
			return nil, 0, fmt.Errorf("the rule at line %d is not one \"- {...}\" line; edit the file by hand", r.Line)
		}
		at[t.Value], last = i, i
	}
	return at, last, nil
}

func splitLines(b []byte) ([]string, string) {
	eol := "\n"
	if bytes.Contains(b, []byte("\r\n")) {
		eol = "\r\n"
	}
	return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), eol
}

// joinChecked refuses an edit that leaves the rules unreadable.
func joinChecked(lines []string, eol string) ([]byte, error) {
	b := []byte(strings.Join(lines, eol))
	var n Naming
	if err := yaml.Unmarshal(b, &n); err != nil {
		return nil, err
	}
	return b, n.validate()
}

func (r namingRule) line(indent string) string {
	var parts []string
	add := func(k, v string) {
		if v = strings.Join(strings.Fields(v), " "); v == "" {
			return
		}
		var q bytes.Buffer
		e := json.NewEncoder(&q)
		e.SetEscapeHTML(false)
		_ = e.Encode(v) // a JSON string is a YAML double-quoted one
		parts = append(parts, k+": "+strings.TrimSpace(q.String()))
	}
	parts = append(parts, "type: "+r.Type)
	add("pattern", r.Pattern)
	if r.SameAs != "" {
		parts = append(parts, "same_as: "+r.SameAs)
	}
	add("example", r.Example)
	add("source", r.Source)
	add("note", r.Note)
	return indent + "- {" + strings.Join(parts, ", ") + "}"
}

// setRule adds the rule to the scope, or replaces the one for its type.
func setRule(b []byte, scope string, r namingRule) ([]byte, error) {
	if !objectType.MatchString(r.Type) {
		return nil, fmt.Errorf("naming.type %q is not a four-character object type", r.Type)
	}
	if (r.Pattern == "") == (r.SameAs == "") {
		return nil, errors.New("naming needs either pattern or same_as")
	}
	if r.SameAs != "" && !objectType.MatchString(r.SameAs) {
		return nil, fmt.Errorf("naming.same_as %q is not an object type", r.SameAs)
	}
	if r.Pattern != "" && r.Example == "" {
		return nil, errors.New("naming needs an example")
	}
	lines, eol := splitLines(b)
	at, last, err := ruleLines(b, scope, lines)
	if err != nil {
		return nil, err
	}
	indent := lines[last][:strings.Index(lines[last], "-")]
	if i, ok := at[r.Type]; ok {
		lines[i] = r.line(indent)
	} else {
		lines = append(lines[:last+1], append([]string{r.line(indent)}, lines[last+1:]...)...)
	}
	return joinChecked(lines, eol)
}

func addException(b []byte, scope, name string) ([]byte, error) {
	if !objectName.MatchString(name) {
		return nil, fmt.Errorf("exception.name %q is not an object name", name)
	}
	lines, eol := splitLines(b)
	_, last, err := ruleLines(b, scope, lines)
	if err != nil {
		return nil, err
	}
	s, err := scopeNode(b, scope)
	if err != nil {
		return nil, err
	}
	indent := lines[last][:strings.Index(lines[last], "-")]
	add := []string{indent + "- " + name}
	if ex := yamlChild(s, "exceptions"); ex != nil && len(ex.Content) > 0 {
		for _, c := range ex.Content {
			if strings.EqualFold(c.Value, name) {
				return nil, fmt.Errorf("%s is an exception already", name)
			}
		}
		last = ex.Content[len(ex.Content)-1].Line - 1
		if !strings.HasPrefix(strings.TrimSpace(lines[last]), "- ") {
			return nil, errors.New("the exceptions are not one per line; edit the file by hand")
		}
		add[0] = lines[last][:strings.Index(lines[last], "-")] + "- " + name
	} else if ex != nil {
		return nil, errors.New("the scope has an empty exceptions list; edit the file by hand")
	} else {
		add = []string{strings.TrimSuffix(indent, "  ") + "exceptions:", add[0]}
	}
	lines = append(lines[:last+1], append(add, lines[last+1:]...)...)
	return joinChecked(lines, eol)
}

// switchRule turns one rule on or off by its "off: true" mark.
func switchRule(b []byte, scope, typ string, on bool) ([]byte, error) {
	lines, eol := splitLines(b)
	at, _, err := ruleLines(b, scope, lines)
	if err != nil {
		return nil, err
	}
	i, ok := at[typ]
	if !ok {
		return nil, fmt.Errorf("scope %q has no rule for %s", scope, typ)
	}
	l := offFalse.ReplaceAllString(offMark.ReplaceAllString(lines[i], "$1"), "$1")
	if !on {
		j := strings.LastIndex(l, "}")
		l = l[:j] + ", off: true" + l[j:]
	}
	lines[i] = l
	out, err := joinChecked(lines, eol)
	if err != nil {
		return nil, err
	}
	// The mark must have landed on this rule, not in one of its texts.
	var n Naming
	_ = yaml.Unmarshal(out, &n)
	for _, r := range n.Scopes[scope].Rules {
		if r.Type == typ && r.Off == on {
			return nil, errors.New("the rule line could not be changed; edit the file by hand")
		}
	}
	return out, nil
}

// SetRuleOn switches one naming rule of a project.
func SetRuleOn(dir, scope, typ string, on bool) error {
	projectMu.Lock()
	defer projectMu.Unlock()
	_, b, err := readNaming(dir)
	if err != nil {
		return err
	}
	out, err := switchRule(b, scope, typ, on)
	if err != nil {
		return err
	}
	if err := writeRules(filepath.Join(dir, filepath.FromSlash(NamingFile)), out); err != nil {
		return err
	}
	word := "Tắt"
	if on {
		word = "Bật"
	}
	return note(dir, fmt.Sprintf("%s quy tắc đặt tên %s (%s)", word, typ, scope))
}
