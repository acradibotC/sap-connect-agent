package cleancore

import (
	"regexp"
	"strings"

	"github.com/acradibotC/sap-connect-agent/pkg/abaplint"
)

// Use is a name some code refers to.
type Use struct {
	Ref
	Line int
	// Sure is true when the place in the statement can only name a repository
	// object. A name after TYPE may be a local type, so one that is in none
	// of SAP's lists is not a finding.
	Sure bool
}

var words = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$|^/[A-Za-z0-9_]+/[A-Za-z0-9_]+$`)

// builtin are ABAP's own types and the words that follow TYPE without being a
// type.
var builtin = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`I INT8 F P C N D T X STRING XSTRING DECFLOAT16 DECFLOAT34 B S UTCLONG ANY DATA OBJECT CLIKE CSEQUENCE
		XSEQUENCE NUMERIC SIMPLE DECFLOAT TABLE STANDARD SORTED HASHED INDEX REF TO LINE OF RANGE ENHANCED STRUCTURE FOR READ CREATE UPDATE DELETE
		ACTION REPORTED FAILED MAPPED RESPONSE REQUEST EARLY LATE PERMISSIONS EVENT ABAP_BOOL ABAP_TRUE ABAP_FALSE SY SYST ME SUPER SCREEN`) {
		builtin[w] = true
	}
}

// Uses lists the global objects ABAP source refers to, each once, at the
// first line it appears on. It reads the source only, so a name built at run
// time is not seen.
func Uses(source string) []Use {
	lexer := &abaplint.Lexer{}
	var toks []abaplint.Token
	for _, t := range lexer.Run(source) {
		if t.Type != abaplint.TokenComment && strings.TrimSpace(t.Str) != "" {
			toks = append(toks, t)
		}
	}
	up := func(i int) string {
		if i < 0 || i >= len(toks) {
			return ""
		}
		if toks[i].Type == abaplint.TokenString {
			return "'"
		}
		return strings.ToUpper(toks[i].Str)
	}

	// What the source defines itself is not a dependency.
	local := map[string]bool{}
	for i := range toks {
		switch up(i) {
		case "CLASS", "INTERFACE":
			local[up(i+1)] = true
		case "WITH":
			// A common table expression: WITH +name AS ( … ).
			local[strings.TrimPrefix(up(i+1), "+")] = true
		}
	}
	// CLASS cl_x DEFINITION LOAD and … DEFERRED name an object defined
	// elsewhere; with only that line, the first would hide a real use.
	for i := range toks {
		if up(i) == "CLASS" && up(i+2) == "DEFINITION" && up(i+3) == "LOAD" {
			delete(local, up(i+1))
		}
	}

	var out []Use
	seen := map[string]int{}
	add := func(typ, name string, line int, sure bool) {
		name = strings.ToUpper(strings.Trim(name, "'`"))
		name, _, _ = strings.Cut(name, "-") // mara-matnr
		if name == "" || !words.MatchString(name) || builtin[name] || local[name] {
			return
		}
		key := typ + " " + name
		if i, ok := seen[key]; ok {
			out[i].Sure = out[i].Sure || sure
			return
		}
		seen[key] = len(out)
		out = append(out, Use{Ref{typ, name}, line, sure})
	}
	start := "" // first word of the statement
	inSelect := false
	for i := range toks {
		w, line := up(i), toks[i].Row
		if i == 0 || up(i-1) == "." || (start == "" && w != ":") {
			start = w
			inSelect = false
		}
		if w == "." {
			start = ""
			continue
		}
		if w == "SELECT" {
			inSelect = true
		}
		next := up(i + 1)
		switch w {
		case "=>":
			// Left of => stands a class or an interface, never a variable.
			add("CLAS", up(i-1), line, true)
		case "FUNCTION":
			if up(i-1) == "CALL" && next == "'" {
				add("FUNC", toks[i+1].Str, line, true)
			}
		case "NEW":
			if next != "#" && up(i+2) != "" && strings.HasPrefix(up(i+2), "(") {
				add("", up(i+1), line, false)
			}
		case "FROM", "JOIN":
			switch {
			case start == "CLASS" && up(i-1) == "INHERITING":
				add("CLAS", next, line, true)
			case start == "LOOP", start == "APPEND", start == "READ", start == "INSERT", start == "MODIFY", start == "DELETE" && !dbDelete(up, i), start == "IMPORT", start == "CLASS":
				// internal tables
			case start == "SELECT" || start == "OPEN" || start == "WITH" || start == "DELETE" || inSelect:
				if next == "(" {
					next = up(i + 2)
				}
				add("TABL", next, line, true)
			}
		case "INTERFACES":
			for j := i + 1; j < len(toks) && up(j) != "."; j++ {
				if p := up(j - 1); p == ":" || p == "," || p == "INTERFACES" {
					add("INTF", up(j), line, true)
				}
			}
		case "TABLES":
			if start == "TABLES" {
				for j := i + 1; j < len(toks) && up(j) != "."; j++ {
					add("TABL", up(j), toks[j].Row, true)
				}
			}
		case "CATCH", "RAISING":
			for j := i + 1; j < len(toks) && up(j) != "." && up(j) != "INTO" && up(j) != ","; j++ {
				if strings.HasPrefix(up(j), "CX_") || strings.HasPrefix(up(j), "/") {
					add("CLAS", up(j), line, true)
				}
			}
		case "SUBMIT":
			if start == "SUBMIT" {
				add("PROG", next, line, true)
			}
		case "TYPE", "LIKE":
			j := i + 1
			ref := false
			for j < len(toks) && (up(j) == "STANDARD" || up(j) == "SORTED" || up(j) == "HASHED" || up(j) == "TABLE" || up(j) == "OF" ||
				up(j) == "REF" || up(j) == "TO" || up(j) == "LINE" || up(j) == "RANGE") {
				ref = ref || up(j) == "REF"
				j++
			}
			// x=>ty is the class's, and => has it already.
			if w == "TYPE" && up(j+1) != "=>" {
				add("", up(j), line, ref && globalClass(up(j)))
			}
		}
		// UPDATE dbtab SET …, INSERT dbtab FROM …, MODIFY dbtab FROM …
		if w == start && (w == "UPDATE" || w == "INSERT" || w == "MODIFY") {
			j := i + 1
			if next == "INTO" {
				j++
			}
			if f := up(j + 1); f == "SET" || f == "FROM" || f == "VALUES" {
				add("TABL", up(j), line, false)
			}
		}
	}
	return out
}

func globalClass(name string) bool {
	return strings.HasPrefix(name, "CL_") || strings.HasPrefix(name, "IF_") || strings.HasPrefix(name, "CX_")
}

// dbDelete says whether the FROM at i belongs to DELETE FROM dbtab, and not
// to DELETE itab FROM 2.
func dbDelete(up func(int) string, i int) bool { return up(i-1) == "DELETE" }

var (
	cdsComment = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)
	cdsUse     = regexp.MustCompile(`(?i)\b(?:from|join|projection\s+on|association\s*(?:\[[^\]]*\]|of\s+\w+\s+to\s+\w+)?\s*to(?:\s+parent)?|composition\s*(?:\[[^\]]*\])?\s*of)\s+([A-Za-z/][A-Za-z0-9_/]*)`)
)

// CDSUses lists the entities a CDS view reads or is associated to.
func CDSUses(source string) []Use {
	blank := cdsComment.ReplaceAllStringFunc(source, func(s string) string {
		return strings.Repeat("\n", strings.Count(s, "\n"))
	})
	var out []Use
	seen := map[string]bool{}
	for _, m := range cdsUse.FindAllStringSubmatchIndex(blank, -1) {
		name := strings.ToUpper(blank[m[2]:m[3]])
		if seen[name] || name == "PARENT" {
			continue
		}
		seen[name] = true
		out = append(out, Use{Ref{"", name}, strings.Count(blank[:m[2]], "\n") + 1, true})
	}
	return out
}
