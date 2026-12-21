// Package cleancore answers which SAP objects are released for ABAP Cloud and
// what replaces the ones that are not.
//
// The facts are SAP's own lists from the Cloudification Repository
// (https://github.com/SAP/abap-atc-cr-cv-s4hc, Apache-2.0). All of them are
// packed into the binary, so a lookup needs no network and no object name
// leaves the machine; Refresh fetches newer ones on request. The idea of
// offering them to an agent comes from ROSA (github.com/ClementRingot/ROSA,
// MIT); no code of it is used here.
package cleancore

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed data.tsv.gz
var packed []byte

// Dataset is one of SAP's lists.
type Dataset struct {
	ID    string // btp, public, 2023_3, …; classic is the list of classic APIs
	File  string // its name in SAP's repository
	Title string
}

// Datasets in the order of their bit in the packed data. Append only.
var Datasets = []Dataset{
	{"btp", "objectReleaseInfo_BTPLatest.json", "SAP BTP ABAP environment"},
	{"public", "objectReleaseInfoLatest.json", "S/4HANA Cloud Public Edition"},
	{"classic", "objectClassifications_SAP.json", "classic APIs"},
	{"2022_0", "objectReleaseInfo_PCE2022.json", "S/4HANA 2022 FPS00"},
	{"2022_1", "objectReleaseInfo_PCE2022_1.json", "S/4HANA 2022 FPS01"},
	{"2022_2", "objectReleaseInfo_PCE2022_2.json", "S/4HANA 2022 FPS02"},
	{"2023_0", "objectReleaseInfo_PCE2023_0.json", "S/4HANA 2023 FPS00"},
	{"2023_1", "objectReleaseInfo_PCE2023_1.json", "S/4HANA 2023 FPS01"},
	{"2023_2", "objectReleaseInfo_PCE2023_2.json", "S/4HANA 2023 FPS02"},
	{"2023_3", "objectReleaseInfo_PCE2023_3.json", "S/4HANA 2023 FPS03"},
	{"2025_0", "objectReleaseInfo_PCE2025_0.json", "S/4HANA 2025 FPS00"},
	{"2025_1", "objectReleaseInfo_PCE2025_1.json", "S/4HANA 2025 FPS01"},
	{"2025_2", "objectReleaseInfo_PCE2025_2.json", "S/4HANA 2025 FPS02"},
}

// Latest is the newest on-premise / private cloud list.
const Latest = "2025_2"

func datasetIndex(id string) int {
	for i, d := range Datasets {
		if d.ID == id {
			return i
		}
	}
	return -1
}

// TitleOf names a dataset for a reader.
func TitleOf(id string) string {
	if i := datasetIndex(id); i >= 0 {
		return Datasets[i].Title
	}
	return id
}

// Ref names an object.
type Ref struct{ Type, Name string }

// Entry is one object as a list states it.
type Entry struct {
	Type, Name           string // CDS_STOB I_PRODUCT, FUNC BAPI_…
	TadirType, TadirName string // the repository object it is in: DDLS I_PRODUCT
	Component            string // application component, LO-MD-MM
	State                string // released, deprecated, notToBeReleased, classicAPI, noAPI, …
	Successors           []Ref
	Concept              string // a replacement that is not an object
}

// List is one dataset, indexed.
type List struct {
	Dataset Dataset
	AsOf    string // date of SAP's repository the data was taken from
	Entries []*Entry
	byName  map[string][]*Entry
	byTadir map[string][]*Entry
}

func newList(d Dataset, asOf string, entries []*Entry) *List {
	l := &List{Dataset: d, AsOf: asOf, Entries: entries, byName: make(map[string][]*Entry, len(entries)), byTadir: map[string][]*Entry{}}
	for _, e := range entries {
		l.byName[e.Name] = append(l.byName[e.Name], e)
		if e.TadirName != e.Name {
			l.byTadir[e.TadirName] = append(l.byTadir[e.TadirName], e)
		}
	}
	return l
}

// Find gives the entries of a name, of the given type when one is asked. A
// name that is only a repository object (a function group, a class pool)
// answers with the objects in it.
func (l *List) Find(objType, name string) []*Entry {
	name = strings.ToUpper(strings.TrimSpace(name))
	var out []*Entry
	for _, e := range l.byName[name] {
		if e.isType(objType) {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		for _, e := range l.byTadir[name] {
			if e.isType(objType) {
				out = append(out, e)
			}
		}
	}
	return out
}

func (e *Entry) isType(t string) bool {
	t = strings.ToUpper(strings.TrimSpace(t))
	switch t {
	case "":
		return true
	case "CDS", "VIEW":
		return strings.HasPrefix(e.Type, "CDS") || e.TadirType == "DDLS"
	}
	return e.Type == t || e.TadirType == t
}

// Pack writes entries of several datasets as the packed form: one line per
// distinct statement, with the datasets making it as a bit mask.
func Pack(w io.Writer, asOf string, lists map[string][]*Entry) error {
	mask := map[string]uint32{}
	var order []string
	for i, d := range Datasets {
		for _, e := range lists[d.ID] {
			line := e.line()
			if _, ok := mask[line]; !ok {
				order = append(order, line)
			}
			mask[line] |= 1 << i
		}
	}
	z, _ := gzip.NewWriterLevel(w, gzip.BestCompression)
	fmt.Fprintf(z, "#%s\n", asOf)
	for _, line := range order {
		fmt.Fprintf(z, "%s\t%x\n", line, mask[line])
	}
	return z.Close()
}

func (e *Entry) line() string {
	tt, tn := e.TadirType, e.TadirName
	if tt == e.Type {
		tt = ""
	}
	if tn == e.Name {
		tn = ""
	}
	var succ []string
	for _, s := range e.Successors {
		succ = append(succ, s.Type+":"+s.Name)
	}
	return strings.Join([]string{e.Type, e.Name, tt, tn, e.Component, e.State, strings.Join(succ, ","), e.Concept}, "\t")
}

var (
	unpackOnce sync.Once
	unpacked   map[string][]*Entry
	unpackDate string
	unpackErr  error
)

func unpack() {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		unpackErr = err
		return
	}
	unpacked = map[string][]*Entry{}
	sc := bufio.NewScanner(z)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if d, ok := strings.CutPrefix(sc.Text(), "#"); ok {
			unpackDate = d
			continue
		}
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 9 {
			unpackErr = fmt.Errorf("packed release data: a line of %d fields", len(f))
			return
		}
		e := &Entry{Type: f[0], Name: f[1], TadirType: f[2], TadirName: f[3], Component: f[4], State: f[5], Concept: f[7]}
		if e.TadirType == "" {
			e.TadirType = e.Type
		}
		if e.TadirName == "" {
			e.TadirName = e.Name
		}
		if f[6] != "" {
			for _, s := range strings.Split(f[6], ",") {
				t, n, _ := strings.Cut(s, ":")
				e.Successors = append(e.Successors, Ref{t, n})
			}
		}
		m, err := strconv.ParseUint(f[8], 16, 32)
		if err != nil {
			unpackErr = err
			return
		}
		for i, d := range Datasets {
			if m&(1<<i) != 0 {
				unpacked[d.ID] = append(unpacked[d.ID], e)
			}
		}
	}
	unpackErr = sc.Err()
}

var (
	listMu sync.Mutex
	lists  = map[string]*List{}
	// cacheDir is where Refresh keeps what it fetched; a variable for tests.
	cacheDir = func() (string, error) {
		d, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(d, "vsp", "cleancore"), nil
	}
)

// Load gives a dataset: the refreshed copy when there is a newer one, else
// the one in the binary.
func Load(id string) (*List, error) {
	i := datasetIndex(id)
	if i < 0 {
		return nil, fmt.Errorf("no list %q; there are %s", id, strings.Join(datasetIDs(), ", "))
	}
	listMu.Lock()
	defer listMu.Unlock()
	if l := lists[id]; l != nil {
		return l, nil
	}
	unpackOnce.Do(unpack)
	if unpackErr != nil {
		return nil, unpackErr
	}
	l := newList(Datasets[i], unpackDate, unpacked[id])
	if c := loadCached(Datasets[i]); c != nil && c.AsOf > l.AsOf {
		l = c
	}
	lists[id] = l
	return l, nil
}

func datasetIDs() []string {
	var out []string
	for _, d := range Datasets {
		out = append(out, d.ID)
	}
	return out
}

func loadCached(d Dataset) *List {
	dir, err := cacheDir()
	if err != nil {
		return nil
	}
	p := filepath.Join(dir, d.File)
	st, err := os.Stat(p)
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	entries, err := Decode(b)
	if err != nil {
		return nil
	}
	return newList(d, st.ModTime().Format(time.DateOnly), entries)
}

// Decode reads one of SAP's JSON files.
func Decode(b []byte) ([]*Entry, error) {
	type obj struct {
		TadirObject  string `json:"tadirObject"`
		TadirObjName string `json:"tadirObjName"`
		ObjectType   string `json:"objectType"`
		ObjectKey    string `json:"objectKey"`
	}
	var f struct {
		Release  []json.RawMessage `json:"objectReleaseInfo"`
		Classify []json.RawMessage `json:"objectClassifications"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	clean := func(s string) string {
		return strings.TrimSpace(strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s))
	}
	up := func(s string) string { return strings.ToUpper(clean(s)) }
	var out []*Entry
	for _, raw := range append(f.Release, f.Classify...) {
		var o struct {
			obj
			Component  string `json:"applicationComponent"`
			State      string `json:"state"`
			Successors []obj  `json:"successors"`
			Concept    string `json:"successorConceptName"`
		}
		if err := json.Unmarshal(raw, &o); err != nil {
			return nil, err
		}
		e := &Entry{Type: up(o.ObjectType), Name: up(o.ObjectKey), TadirType: up(o.TadirObject), TadirName: up(o.TadirObjName),
			Component: clean(o.Component), State: clean(o.State), Concept: clean(o.Concept)}
		for _, s := range o.Successors {
			r := Ref{up(s.ObjectType), up(s.ObjectKey)}
			if r.Name == "" {
				r = Ref{up(s.TadirObject), up(s.TadirObjName)}
			}
			e.Successors = append(e.Successors, r)
		}
		if e.Name == "" {
			e.Type, e.Name = e.TadirType, e.TadirName
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no objects in the file")
	}
	return out, nil
}
