package mcp

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/acradibotC/sap-connect-agent/pkg/adt"
	"github.com/acradibotC/sap-connect-agent/pkg/cleancore"
	"github.com/acradibotC/sap-connect-agent/pkg/graph/adtsource"
)

// Which SAP objects are released, and what replaces the ones that are not:
// analyze type=released_api, released_search and released_check, from SAP's
// lists in pkg/cleancore. The first two need no request to SAP beyond the
// component list of an on-premise system; the third reads source.

const (
	maxReleasedNames = 100
	maxCheckObjects  = 100
)

// systemRelease remembers, per server, the S/4HANA release its component list
// named, so a series of lookups asks once.
var systemRelease sync.Map // *Server → cleancore.Target

// releaseTarget says which of SAP's lists holds for this system: what the
// caller names, else what the address and the installed components say.
func (s *Server) releaseTarget(ctx context.Context, args map[string]any) (cleancore.Target, error) {
	version := strings.ToLower(strings.TrimSpace(getStringParam(args, "version")))
	kind := strings.ToLower(getStringParam(args, "system_type"))
	switch kind {
	case "btp", "btp-abap", "steampunk":
		return cleancore.Target{ID: "btp", Cloud: true}, nil
	case "public", "s4-public", "s4-public-cloud", "public_cloud":
		return cleancore.Target{ID: "public", Cloud: true}, nil
	case "", "auto", "private", "s4-private", "private_cloud", "onprem", "on-prem", "on_premise":
	default:
		return cleancore.Target{}, fmt.Errorf("system_type %q is not known; use btp, public, private or onprem", kind)
	}
	if version != "" {
		if len(version) == 4 {
			version += "_0"
		}
		if _, err := cleancore.Load(version); err != nil || version == "classic" {
			return cleancore.Target{}, fmt.Errorf("version %q is not known; use 2022_0 to %s (year and feature pack)", version, cleancore.Latest)
		}
		return cleancore.Target{ID: version, Cloud: version == "btp" || version == "public"}, nil
	}
	if kind == "" || kind == "auto" {
		if s.config != nil {
			if id := cloudListOf(s.config.BaseURL); id != "" {
				return cleancore.Target{ID: id, Cloud: true}, nil
			}
		}
	}
	if t, ok := systemRelease.Load(s); ok {
		return t.(cleancore.Target), nil
	}
	t := cleancore.Target{ID: cleancore.Latest, Note: "the system's S/4HANA release could not be read, so this is the newest list; pass version (for example 2023_1) for another"}
	if s.adtClient != nil {
		comps, err := s.adtClient.GetInstalledComponents(ctx)
		if err != nil {
			return t, nil // not remembered: the next call may succeed
		}
		t = releaseOfComponents(comps)
	}
	systemRelease.Store(s, t)
	return t, nil
}

// cloudListOf reads the kind of system off its address, "" for one that is
// not SAP's public cloud.
func cloudListOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case strings.HasSuffix(h, ".s4hana.cloud.sap") || strings.HasSuffix(h, ".s4hana.ondemand.com"):
		return "public"
	case strings.HasSuffix(h, ".hana.ondemand.com"):
		return "btp"
	}
	return ""
}

// releaseOfComponents finds the list of an S/4HANA system from its S4CORE
// component: 107 is 2022, 108 is 2023, 109 is 2025, and the support package is
// the feature pack.
func releaseOfComponents(comps []adt.InstalledComponent) cleancore.Target {
	years := map[string]string{"107": "2022", "108": "2023", "109": "2025"}
	for _, c := range comps {
		if !strings.EqualFold(c.Name, "S4CORE") {
			continue
		}
		year, ok := years[strings.TrimSpace(c.Release)]
		if !ok {
			return cleancore.Target{ID: cleancore.Latest, Note: fmt.Sprintf("SAP publishes no list for S4CORE %s, so this is the newest one", c.Release)}
		}
		sp := 0
		if len(c.SupportPack) >= 2 {
			fmt.Sscanf(strings.TrimLeft(c.SupportPack[len(c.SupportPack)-2:], "0")+" ", "%d", &sp)
		}
		for ; sp >= 0; sp-- {
			id := fmt.Sprintf("%s_%d", year, sp)
			if _, err := cleancore.Load(id); err == nil {
				return cleancore.Target{ID: id}
			}
		}
	}
	return cleancore.Target{ID: cleancore.Latest, Note: "this is not an S/4HANA system; the newest S/4HANA list shows what will hold there"}
}

// prepareRelease finds the target and, when asked, fetches SAP's newest lists.
func (s *Server) prepareRelease(ctx context.Context, args map[string]any) (cleancore.Target, *mcp.CallToolResult) {
	t, err := s.releaseTarget(ctx, args)
	if err != nil {
		return t, newToolResultError(err.Error())
	}
	if refresh, _ := getBoolParam(args, "refresh"); refresh {
		if err := cleancore.Refresh(ctx, t.ID, "classic"); err != nil {
			return t, newToolResultError(err.Error() + ". Without refresh the lists that came with sca-m are used.")
		}
	}
	return t, nil
}

func releaseHeader(t cleancore.Target) string {
	asOf := ""
	if l, err := cleancore.Load(t.ID); err == nil {
		asOf = l.AsOf
	}
	h := fmt.Sprintf("SAP's list for %s, as of %s", cleancore.TitleOf(t.ID), asOf)
	if t.Note != "" {
		h += " (" + t.Note + ")"
	}
	return h + ".\n"
}

// namesParam takes names as an array or as one comma-separated string.
func namesParam(args map[string]any, keys ...string) []string {
	var out []string
	for _, k := range keys {
		switch v := args[k].(type) {
		case string:
			out = append(out, strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' })...)
		case []any:
			for _, x := range v {
				if str, ok := x.(string); ok && strings.TrimSpace(str) != "" {
					out = append(out, strings.TrimSpace(str))
				}
			}
		}
	}
	return out
}

// handleReleasedAPI answers analyze type=released_api.
func (s *Server) handleReleasedAPI(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	names := namesParam(args, "names", "name", "object_name")
	if len(names) == 0 {
		return newToolResultError(`names is required: SAP(action="analyze", params={"type": "released_api", "names": ["MARA", "BAPI_MATERIAL_SAVEDATA"]})`), nil
	}
	if len(names) > maxReleasedNames {
		return newToolResultError(fmt.Sprintf("%d names; at most %d in one call", len(names), maxReleasedNames)), nil
	}
	t, bad := s.prepareRelease(ctx, args)
	if bad != nil {
		return bad, nil
	}
	var sb strings.Builder
	sb.WriteString(releaseHeader(t))
	for _, n := range names {
		vs, err := cleancore.Assess(t, getStringParam(args, "object_type"), n)
		if err != nil {
			return newToolResultError(err.Error()), nil
		}
		for i, v := range vs {
			if i == 10 {
				fmt.Fprintf(&sb, "- … %d more objects belong to %s; give object_type\n", len(vs)-i, strings.ToUpper(n))
				break
			}
			sb.WriteString("- " + verdictText(t, v) + "\n")
		}
	}
	sb.WriteString("An object that is not in the lists is internal, or does not exist. The state on the system itself is read target=\"API_STATE <object URI>\"; ATC has the last word.")
	return mcp.NewToolResultText(sb.String()), nil
}

// verdictText words one verdict on one line.
func verdictText(t cleancore.Target, v cleancore.Verdict) string {
	what := strings.TrimSpace(v.Type + " " + v.Name)
	if v.Custom {
		return what + ": a customer object, in none of SAP's lists; its own release contract is on the system (read target=\"API_STATE …\")"
	}
	var b strings.Builder
	b.WriteString(what + ": ")
	switch {
	case v.Usable && v.State == "deprecated":
		b.WriteString("released but DEPRECATED")
	case v.Usable:
		b.WriteString("RELEASED")
	case v.State == "":
		b.WriteString("NOT RELEASED (not in SAP's lists)")
	default:
		b.WriteString("NOT RELEASED (" + v.State + ")")
	}
	fmt.Fprintf(&b, ", Clean Core level %s", v.Level)
	if !v.Usable && t.Cloud {
		b.WriteString(", cannot be used on this system")
	}
	if r := replacementText(v); r != "" {
		b.WriteString("; use " + r)
	}
	return b.String()
}

func replacementText(v cleancore.Verdict) string {
	var parts []string
	for i, s := range v.Successors {
		if i == 8 {
			parts = append(parts, fmt.Sprintf("… %d more", len(v.Successors)-i))
			break
		}
		p := s.Type + " " + s.Name
		if !s.Released {
			p += " (not released in this system's list)"
		}
		parts = append(parts, p)
	}
	if v.Concept != "" {
		parts = append(parts, v.Concept)
	}
	out := strings.Join(parts, ", ")
	if out != "" && v.SuccessorFrom != "" {
		out += " [named by the list for " + cleancore.TitleOf(v.SuccessorFrom) + "]"
	}
	return out
}

// handleReleasedSearch answers analyze type=released_search.
func (s *Server) handleReleasedSearch(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	query := getStringParam(args, "query")
	if strings.TrimSpace(query) == "" {
		return newToolResultError(`query is required: SAP(action="analyze", params={"type": "released_search", "query": "purchase order item", "object_type": "CDS"})`), nil
	}
	max := 20
	if m, ok := args["max"].(float64); ok && m > 0 && m <= 200 {
		max = int(m)
	}
	t, bad := s.prepareRelease(ctx, args)
	if bad != nil {
		return bad, nil
	}
	l, err := cleancore.Load(t.ID)
	if err != nil {
		return newToolResultError(err.Error()), nil
	}
	hits, total := cleancore.Search(l, query, getStringParam(args, "object_type"), max)
	var sb strings.Builder
	sb.WriteString(releaseHeader(t))
	if total == 0 {
		sb.WriteString("No released object has all of these words in its name. Object names are English; try fewer or other words.")
		return mcp.NewToolResultText(sb.String()), nil
	}
	fmt.Fprintf(&sb, "%d released objects match, the closest %d:\n", total, len(hits))
	for _, e := range hits {
		fmt.Fprintf(&sb, "- %s %s (%s)\n", e.Type, e.Name, e.Component)
	}
	return mcp.NewToolResultText(strings.TrimRight(sb.String(), "\n")), nil
}

// codeUse is a finding of released_check: an object, and where it is used.
type codeUse struct {
	verdict cleancore.Verdict
	where   []string
}

// handleReleasedCheck answers analyze type=released_check: which SAP objects
// a piece of code, an object or a package uses that are not released.
func (s *Server) handleReleasedCheck(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	source := getStringParam(args, "source")
	objType := strings.ToUpper(getStringParam(args, "object_type"))
	name := strings.ToUpper(getStringParam(args, "object_name"))
	if name == "" {
		name = strings.ToUpper(getStringParam(args, "name"))
	}
	pkg := strings.ToUpper(getStringParam(args, "package"))
	if source == "" && pkg == "" && (name == "" || objType == "") {
		return newToolResultError("give package, or object_type and object_name, or source"), nil
	}
	if source == "" && s.adtClient == nil {
		return newToolResultError("no SAP connection; give source"), nil
	}
	t, bad := s.prepareRelease(ctx, args)
	if bad != nil {
		return bad, nil
	}

	found := map[string]*codeUse{}
	unlisted := map[string]bool{}
	ok := map[string]bool{}
	read := 0
	check := func(objType, object, source string) error {
		uses := cleancore.Uses
		if objType == "DDLS" {
			uses = cleancore.CDSUses
		}
		for _, u := range uses(source) {
			if cleancore.IsCustom(u.Name) {
				continue
			}
			vs, err := cleancore.Assess(t, u.Type, u.Name)
			if err != nil {
				return err
			}
			if vs[0].State == "" && u.Type != "" {
				// The place says TABL for a CDS view too, and CLAS for an
				// interface: ask again by name alone.
				if vs, err = cleancore.Assess(t, "", u.Name); err != nil {
					return err
				}
				if vs[0].State == "" {
					vs[0].Type = u.Type
				}
			}
			v := vs[0]
			for _, o := range vs {
				if o.Usable {
					v = o
				}
			}
			switch {
			case v.State == "" && !u.Sure:
				unlisted[u.Name] = true
				continue
			case v.Usable && v.State != "deprecated":
				ok[v.Name] = true
				continue
			}
			f := found[v.Name]
			if f == nil {
				f = &codeUse{verdict: v}
				found[v.Name] = f
			}
			f.where = append(f.where, fmt.Sprintf("%s:%d", object, u.Line))
		}
		read++
		return nil
	}

	var gaps []adt.Unsearched
	skipped := map[string]int{} // object types with nothing this check reads
	left := 0
	scope := "the source given"
	switch {
	case source != "":
		if err := check(objType, "source", source); err != nil {
			return newToolResultError(err.Error()), nil
		}
	case pkg != "":
		scope = "package " + pkg
		content, err := s.adtClient.GetPackage(ctx, pkg)
		if err != nil {
			return newToolResultError(fmt.Sprintf("listing package %s: %v", pkg, err)), nil
		}
		groups := map[string]bool{}
		for _, o := range content.Objects {
			if adtsource.SourceKind(o.Type) == "FUGR" {
				groups[strings.ToUpper(o.Name)] = true
			}
		}
		for _, o := range content.Objects {
			kind, parent := adtsource.SourceKind(o.Type), ""
			if strings.HasPrefix(strings.ToUpper(o.Type), "DDLS") {
				kind = "DDLS"
			}
			if kind == "FUNC" {
				parent = adt.FunctionGroupFromURI(o.URI)
				if groups[strings.ToUpper(parent)] {
					continue // read with its group
				}
			}
			if kind == "" {
				if !adtsource.IsNonSourceType(o.Type) {
					typ, _, _ := strings.Cut(strings.ToUpper(o.Type), "/")
					skipped[typ]++
				}
				continue
			}
			if read+len(gaps) >= maxCheckObjects {
				left++
				continue
			}
			src, missed, err := s.readPackageObjectSource(ctx, kind, o.Name, parent)
			if err != nil {
				gaps = append(gaps, adt.Unsearched{Object: kind + " " + o.Name, Reason: err.Error()})
				continue
			}
			for _, m := range missed {
				gaps = append(gaps, adt.Unsearched{Object: kind + " " + o.Name + ": " + m.Object, Reason: m.Reason})
			}
			if err := check(kind, o.Name, src); err != nil {
				return newToolResultError(err.Error()), nil
			}
		}
	default:
		scope = objType + " " + name
		src, missed, err := s.readPackageObjectSource(ctx, objType, name, getStringParam(args, "parent"))
		if err != nil {
			return newToolResultError(fmt.Sprintf("reading %s: %v", scope, err)), nil
		}
		gaps = append(gaps, missed...)
		if err := check(objType, name, src); err != nil {
			return newToolResultError(err.Error()), nil
		}
	}
	if read == 0 {
		return newToolResultError(fmt.Sprintf("%s was not checked: it has no source that could be read.%s", scope,
			noteOrEmpty(adt.UnsearchedNote(gaps, len(gaps), "object")))), nil
	}
	return mcp.NewToolResultText(checkText(t, scope, read, left, found, ok, unlisted, skipped, gaps)), nil
}

func checkText(t cleancore.Target, scope string, read, left int, found map[string]*codeUse, ok, unlisted map[string]bool, skipped map[string]int, gaps []adt.Unsearched) string {
	var sb strings.Builder
	sb.WriteString(releaseHeader(t))
	list := make([]*codeUse, 0, len(found))
	levels := map[string]int{}
	for _, f := range found {
		list = append(list, f)
		levels[f.verdict.Level]++
	}
	// The worst first, then what is used most.
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.verdict.Level != b.verdict.Level {
			return a.verdict.Level > b.verdict.Level
		}
		if len(a.where) != len(b.where) {
			return len(a.where) > len(b.where)
		}
		return a.verdict.Name < b.verdict.Name
	})
	fmt.Fprintf(&sb, "%s, %d object(s) read: %d released SAP objects used, %d to look at (level D %d, C %d, B %d, deprecated %d).\n",
		scope, read, len(ok), len(list), levels["D"], levels["C"], levels["B"], levels["A"])
	for i, f := range list {
		if i == 100 {
			fmt.Fprintf(&sb, "… %d more\n", len(list)-i)
			break
		}
		where := f.where
		more := ""
		if len(where) > 5 {
			where, more = where[:5], fmt.Sprintf(" and %d more", len(f.where)-5)
		}
		fmt.Fprintf(&sb, "- %s\n  used in %s%s\n", verdictText(t, f.verdict), strings.Join(where, ", "), more)
	}
	if left > 0 {
		fmt.Fprintf(&sb, "Stopped at %d objects; %d more were not checked.\n", maxCheckObjects, left)
	}
	if n := adt.UnsearchedNote(gaps, read+len(gaps), "object"); n != "" {
		sb.WriteString(n + "\n")
	}
	if len(skipped) > 0 {
		types := make([]string, 0, len(skipped))
		for typ, n := range skipped {
			types = append(types, fmt.Sprintf("%s %d", typ, n))
		}
		sort.Strings(types)
		fmt.Fprintf(&sb, "Not checked, only ABAP code and CDS views are: %s.\n", strings.Join(types, ", "))
	}
	for n := range found {
		delete(unlisted, n)
	}
	if len(unlisted) > 0 {
		names := make([]string, 0, len(unlisted))
		for n := range unlisted {
			names = append(names, n)
		}
		sort.Strings(names)
		more := ""
		if len(names) > 15 {
			names, more = names[:15], fmt.Sprintf(" and %d more", len(names)-15)
		}
		fmt.Fprintf(&sb, "Types in none of SAP's lists, either local to the code or not released: %s%s.\n", strings.Join(names, ", "), more)
	}
	sb.WriteString("Read from the source: names built at run time are not seen, and a class's local and test includes are not read. ATC has the last word.")
	return sb.String()
}
