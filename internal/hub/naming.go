package hub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// NamingFile is where a project keeps its naming rules, under its folder.
const NamingFile = ".sap/naming.yaml"

type namingRule struct {
	Type    string `yaml:"type" json:"type"`
	Pattern string `yaml:"pattern" json:"pattern,omitempty"`
	SameAs  string `yaml:"same_as" json:"sameAs,omitempty"`
	Example string `yaml:"example" json:"example,omitempty"`
	Source  string `yaml:"source" json:"source,omitempty"`
	Note    string `yaml:"note" json:"note,omitempty"`
	Off     bool   `yaml:"off" json:"off,omitempty"`
}

type namingScope struct {
	Title      string       `yaml:"title"`
	Packages   []string     `yaml:"packages"`
	Mode       string       `yaml:"mode"`
	Rules      []namingRule `yaml:"rules"`
	Exceptions []string     `yaml:"exceptions"`
}

// Naming is a project's naming rules. They only ever remind: a name that
// breaks one is still created.
type Naming struct {
	Status         string                 `yaml:"status"`
	Approved       string                 `yaml:"approved"`
	Systems        []string               `yaml:"systems"`
	IgnorePackages []string               `yaml:"ignore_packages"`
	Default        string                 `yaml:"default"`
	Variables      map[string]string      `yaml:"variables"`
	Scopes         map[string]namingScope `yaml:"scopes"`
	Generated      []namingRule           `yaml:"generated"`
}

// LoadNaming reads the rules of the project: the first NamingFile in dir or a
// folder above it. A project without rules gives nil.
func LoadNaming(dir string) (*Naming, error) {
	for dir != "" {
		file := filepath.Join(dir, filepath.FromSlash(NamingFile))
		b, err := os.ReadFile(file)
		if err == nil {
			var n Naming
			if err := yaml.Unmarshal(b, &n); err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			return &n, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return nil, nil
}

// newObject is an object a call creates.
type newObject struct{ Type, Name, Package string }

var defineStructure = regexp.MustCompile(`(?i)define\s+structure\s+([\w/]+)`)

// createdObject says what a SAP call creates. An edit counts when it names a
// package, which only the creation of an object needs.
func createdObject(args map[string]any) (newObject, bool) {
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, _ := m[k].(string); strings.TrimSpace(v) != "" {
				return strings.ToUpper(strings.TrimSpace(v))
			}
		}
		return ""
	}
	params, _ := args["params"].(map[string]any)
	if s, ok := args["params"].(string); ok {
		_ = json.Unmarshal([]byte(s), &params)
	}
	var typ, name string
	if f := strings.Fields(str(args, "target")); len(f) > 0 {
		typ = f[0]
		if len(f) > 1 {
			name = f[1]
		}
	}
	o := newObject{Type: typ, Name: name, Package: str(params, "package_name", "package")}
	switch str(args, "action") {
	case "EDIT":
		if o.Package == "" {
			return newObject{}, false
		}
	case "CREATE":
		if n := str(params, "name"); n != "" {
			o.Name = n
		}
		switch typ {
		case "OBJECT":
			o.Type = str(params, "object_type")
		case "CLONE":
			o.Type, o.Name = str(params, "object_type"), str(params, "target_name")
		case "PROGRAM":
			o.Type, o.Name = "PROG", str(params, "program_name")
		case "CLASS_WITH_TESTS":
			o.Type, o.Name = "CLAS", str(params, "class_name")
		case "STRUCT":
			o.Type = "TABL"
			if src, _ := params["source"].(string); o.Name == "" {
				if m := defineStructure.FindStringSubmatch(src); m != nil {
					o.Name = strings.ToUpper(m[1])
				}
			}
		case "DEVC":
			o.Package = o.Name
		}
	default:
		return newObject{}, false
	}
	o.Type, _, _ = strings.Cut(o.Type, "/")
	return o, o.Type != "" && o.Name != ""
}

func matchesAny(globs []string, name string) bool {
	for _, g := range globs {
		if ok, _ := path.Match(strings.ToUpper(g), name); ok {
			return true
		}
	}
	return false
}

func (n *Naming) compile(pattern string) (*regexp.Regexp, error) {
	for k, v := range n.Variables {
		pattern = strings.ReplaceAll(pattern, "{"+k+"}", v)
	}
	return regexp.Compile(pattern)
}

// scope picks the rules by package; a package no scope names takes the default.
func (n *Naming) scope(pkg string) (string, namingScope, bool) {
	ids := make([]string, 0, len(n.Scopes))
	for id := range n.Scopes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if matchesAny(n.Scopes[id].Packages, pkg) {
			return id, n.Scopes[id], true
		}
	}
	s, ok := n.Scopes[n.Default]
	return n.Default, s, ok
}

// validate compiles every pattern and tries it on its example.
func (n *Naming) validate() error {
	for _, g := range n.Generated {
		if _, err := n.compile(g.Pattern); err != nil {
			return fmt.Errorf("generated %s: %w", g.Type, err)
		}
	}
	for id, s := range n.Scopes {
		for _, r := range s.Rules {
			re, err := n.compile(r.Pattern)
			if err != nil {
				return fmt.Errorf("rule %s/%s: %w", id, r.Type, err)
			}
			if r.Pattern != "" && r.Example != "" && !re.MatchString(r.Example) {
				return fmt.Errorf("rule %s/%s: the example %s does not match its own pattern", id, r.Type, r.Example)
			}
		}
	}
	return nil
}

// Verdict is what the rules say about one name.
type Verdict struct {
	Result  string `json:"result"`        // ok, bad or skip
	Why     string `json:"why,omitempty"` // of skip: local, ignored, generated, exception, off, none
	Scope   string `json:"scope,omitempty"`
	Title   string `json:"title,omitempty"`
	Example string `json:"example,omitempty"`
	Note    string `json:"note,omitempty"`
}

// Judge tries a name on the rules, approved or not. Local ($) packages,
// generated objects and types without a rule are skipped.
func (n *Naming) Judge(o newObject) (Verdict, error) {
	if strings.HasPrefix(o.Package, "$") {
		return Verdict{Result: "skip", Why: "local"}, nil
	}
	if matchesAny(n.IgnorePackages, o.Package) {
		return Verdict{Result: "skip", Why: "ignored"}, nil
	}
	for _, g := range n.Generated {
		if g.Type != o.Type {
			continue
		}
		re, err := n.compile(g.Pattern)
		if err != nil {
			return Verdict{}, err
		}
		if re.MatchString(o.Name) {
			return Verdict{Result: "skip", Why: "generated"}, nil
		}
	}
	id, s, ok := n.scope(o.Package)
	if !ok {
		return Verdict{Result: "skip", Why: "none"}, nil
	}
	v := Verdict{Result: "skip", Scope: id, Title: s.Title}
	for _, x := range s.Exceptions {
		if strings.EqualFold(x, o.Name) {
			v.Why = "exception"
			return v, nil
		}
	}
	find := func(typ string) *namingRule {
		for i := range s.Rules {
			if s.Rules[i].Type == typ {
				return &s.Rules[i]
			}
		}
		return nil
	}
	r := find(o.Type)
	if r != nil && r.Off {
		v.Why = "off"
		return v, nil
	}
	if r != nil && r.SameAs != "" {
		r = find(r.SameAs)
	}
	if r == nil || r.Pattern == "" {
		v.Why = "none"
		return v, nil
	}
	re, err := n.compile(r.Pattern)
	if err != nil {
		return Verdict{}, fmt.Errorf("rule %s/%s: %w", id, o.Type, err)
	}
	v.Result, v.Example, v.Note = "bad", r.Example, r.Note
	if re.MatchString(o.Name) {
		v.Result = "ok"
	}
	return v, nil
}

// Check returns a reminder when the name breaks an approved rule, or "".
func (n *Naming) Check(system string, o newObject) (string, error) {
	if n == nil || n.Status != "approved" {
		return "", nil
	}
	if len(n.Systems) > 0 && !slices.ContainsFunc(n.Systems, func(s string) bool { return strings.EqualFold(s, system) }) {
		return "", nil
	}
	v, err := n.Judge(o)
	if err != nil || v.Result != "bad" {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Naming reminder: %s %s does not follow this project's rules (%s, scope %s).", o.Type, o.Name, NamingFile, v.Scope)
	if v.Example != "" {
		fmt.Fprintf(&b, " Expected a name like %s.", v.Example)
	}
	if v.Note != "" {
		fmt.Fprintf(&b, " %s.", strings.TrimSuffix(v.Note, "."))
	}
	b.WriteString(" The object was created all the same. Tell the user and ask whether to keep the name; do not rename or delete it on your own.")
	return b.String(), nil
}

// namingReminder is the text to add to the answer of a call that created an
// object, or "". Rules that cannot be read are reported, never in the way.
func (h *Hub) namingReminder(system string, args map[string]any) string {
	o, ok := createdObject(args)
	if !ok {
		return ""
	}
	n, err := LoadNaming(h.Project)
	if err == nil {
		var msg string
		if msg, err = n.Check(system, o); err == nil {
			return msg
		}
	}
	return "Naming rules not checked: " + err.Error()
}
