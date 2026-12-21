package cleancore

import (
	"sort"
	"strings"
)

// Target is the kind of system an answer is for.
type Target struct {
	ID    string // the release list: btp, public, or an S/4HANA version
	Cloud bool   // only released objects may be used at all
	Note  string // how it was chosen, when that needs saying
}

// Verdict is what SAP's lists say about one object on one kind of system.
type Verdict struct {
	Name       string
	Type       string // "" when the object is in no list
	State      string // SAP's own word; "" when it is in no list
	Level      string // Clean Core level A, B, C or D
	Usable     bool   // in ABAP Cloud: released, or released and deprecated
	Custom     bool   // a customer object: the lists say nothing about it
	Successors []Successor
	Concept    string
	// SuccessorFrom is the list the replacements were taken from when the
	// system's own list names none.
	SuccessorFrom string
}

// Successor is a replacement, and whether the system's own list releases it.
type Successor struct {
	Ref
	Released bool
}

// IsCustom says whether a name is in the customer namespace. A name in a
// registered namespace (/ABC/…) may be SAP's or a partner's; the lists decide.
func IsCustom(name string) bool {
	n := strings.ToUpper(strings.TrimSpace(name))
	return n != "" && (n[0] == 'Z' || n[0] == 'Y')
}

// Assess looks an object up for a system. objType may be empty; a name that
// is several objects gives one verdict each.
func Assess(t Target, objType, name string) ([]Verdict, error) {
	name = strings.ToUpper(strings.TrimSpace(name))
	if IsCustom(name) {
		return []Verdict{{Name: name, Type: strings.ToUpper(objType), Custom: true}}, nil
	}
	own, err := Load(t.ID)
	if err != nil {
		return nil, err
	}
	classic, err := Load("classic")
	if err != nil {
		return nil, err
	}
	var out []Verdict
	seen := map[string]int{}
	for _, e := range own.Find(objType, name) {
		v := Verdict{Name: e.Name, Type: e.Type, State: e.State, Concept: e.Concept, Level: "C"}
		if e.State == "released" || e.State == "deprecated" {
			v.Level, v.Usable = "A", true
		}
		for _, s := range e.Successors {
			v.Successors = append(v.Successors, Successor{s, released(own, s)})
		}
		seen[v.Type+" "+v.Name] = len(out)
		out = append(out, v)
	}
	for _, e := range classic.Find(objType, name) {
		level := "B"
		if e.State != "classicAPI" {
			level = "D"
		}
		i, ok := seen[e.Type+" "+e.Name]
		if !ok {
			// A function group found by its name lists its modules; only the
			// object that was asked for is added from here.
			if len(out) > 0 && e.Name != name {
				continue
			}
			out = append(out, Verdict{Name: e.Name, Type: e.Type, State: e.State, Level: level, Concept: e.Concept})
			i = len(out) - 1
			for _, s := range e.Successors {
				out[i].Successors = append(out[i].Successors, Successor{s, released(own, s)})
			}
			continue
		}
		// Not released, and SAP also rates it as a classic API: that rating
		// is the more specific one.
		if !out[i].Usable {
			out[i].Level, out[i].State = level, out[i].State+", "+e.State
		}
	}
	if len(out) == 0 {
		out = append(out, Verdict{Name: name, Type: strings.ToUpper(objType), Level: "C"})
	}
	for i := range out {
		v := &out[i]
		if (v.Usable && v.State != "deprecated") || len(v.Successors) > 0 || v.Concept != "" {
			continue
		}
		// The BTP list, for one, does not carry the S/4HANA tables at all, so
		// what replaces them is asked of the lists that do.
		for _, id := range []string{"public", Latest} {
			if id == t.ID {
				continue
			}
			l, err := Load(id)
			if err != nil {
				return nil, err
			}
			for _, e := range l.Find(v.Type, v.Name) {
				for _, s := range e.Successors {
					v.Successors = append(v.Successors, Successor{s, released(own, s)})
				}
				if v.Concept == "" {
					v.Concept = e.Concept
				}
			}
			if len(v.Successors) > 0 || v.Concept != "" {
				v.SuccessorFrom = id
				break
			}
		}
	}
	return out, nil
}

func released(l *List, r Ref) bool {
	for _, e := range l.Find(r.Type, r.Name) {
		if e.State == "released" {
			return true
		}
	}
	return false
}

// otherWords are the terms people use for what SAP's released names call
// something else.
var otherWords = map[string][]string{
	"material": {"product"}, "vendor": {"supplier"}, "customer": {"businesspartner"},
	"po": {"purchaseorder"}, "so": {"salesorder"}, "pr": {"purchaserequisition"},
	"bom": {"billofmaterial"}, "gl": {"glaccount", "journalentry"}, "article": {"product"},
	"mail": {"email", "mail"}, "email": {"mail"}, "stock": {"materialstock", "stock"},
	"unit": {"unitofmeasure"}, "currency": {"currency"}, "cost": {"cost"},
}

// Search finds the released objects of a list whose name has every word of
// the query, best first. total is how many there are.
func Search(l *List, query, objType string, max int) (hits []*Entry, total int) {
	var words [][]string
	for _, w := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool { return r == ' ' || r == '_' || r == ',' || r == '-' }) {
		if len(w) > 4 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") {
			w = w[:len(w)-1]
		}
		words = append(words, append([]string{w}, otherWords[w]...))
	}
	if len(words) == 0 {
		return nil, 0
	}
	type scored struct {
		e *Entry
		s int
	}
	var found []scored
	for _, e := range l.Entries {
		if e.State != "released" || !e.isType(objType) {
			continue
		}
		name := strings.ToLower(e.Name)
		flat := strings.ReplaceAll(name, "_", "")
		score := 0
		for _, alts := range words {
			best := 0
			for i, a := range alts {
				if len(a) < 3 {
					// Two letters are in everything: they must stand alone.
					if i == 0 && strings.Contains("_"+name+"_", "_"+a+"_") {
						best = 60
					}
					continue
				}
				if strings.Contains(flat, a) {
					best = max2(best, 100-2*i)
				}
			}
			if best == 0 {
				score = -1
				break
			}
			score += best
		}
		if score < 0 {
			continue
		}
		// The shorter the name, the less it is about something else; and what
		// a developer reads from is an interface view.
		score = score/len(words) - len(flat)
		if strings.HasPrefix(name, "i_") {
			score += 15
		}
		if strings.HasPrefix(e.Type, "CDS") || e.Type == "CLAS" || e.Type == "INTF" || e.Type == "BDEF" {
			score += 20
		}
		found = append(found, scored{e, score})
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].s != found[j].s {
			return found[i].s > found[j].s
		}
		return found[i].e.Name < found[j].e.Name
	})
	total = len(found)
	if max > 0 && len(found) > max {
		found = found[:max]
	}
	for _, f := range found {
		hits = append(hits, f.e)
	}
	return hits, total
}

func max2(a, b int) int {
	if a > b {
		return a
	}
	return b
}
