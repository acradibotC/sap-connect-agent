package mcp

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"sort"
	"strings"
	"testing"
)

// Every handler a tool is registered with must also be reached from one of the
// routers of the universal SAP tool, because that tool is the one that ships.
//
// The test before this one compared against a list written by hand, so three
// tools added later (business catalog, IAM app, their assignment) were live in
// expert mode, unreachable through SAP(), and unnoticed. This one reads the
// package: the handler each NewTool is registered with, and everything the
// route functions call, directly or through helpers.
func TestEveryToolHandlerIsRoutedByTheUniversalTool(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string]*ast.FuncDecl{}
	for _, p := range pkgs {
		for _, f := range p.Files {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
					funcs[fd.Name.Name] = fd
				}
			}
		}
	}
	// names is every function of the package a body mentions.
	names := func(n ast.Node) []string {
		var out []string
		ast.Inspect(n, func(x ast.Node) bool {
			switch v := x.(type) {
			case *ast.SelectorExpr:
				if _, ok := funcs[v.Sel.Name]; ok {
					out = append(out, v.Sel.Name)
				}
			case *ast.Ident:
				if _, ok := funcs[v.Name]; ok {
					out = append(out, v.Name)
				}
			}
			return true
		})
		return out
	}

	// tool name -> handler, from AddTool(mcp.NewTool("Name", ...), s.handleX)
	handlerOf := map[string]string{}
	for _, fd := range funcs {
		ast.Inspect(fd.Body, func(x ast.Node) bool {
			call, ok := x.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "AddTool" {
				return true
			}
			newTool, ok := call.Args[0].(*ast.CallExpr)
			if !ok || len(newTool.Args) == 0 {
				return true
			}
			lit, ok := newTool.Args[0].(*ast.BasicLit)
			h, ok2 := call.Args[1].(*ast.SelectorExpr)
			if ok && ok2 {
				handlerOf[strings.Trim(lit.Value, `"`)] = h.Sel.Name
			}
			return true
		})
	}
	if len(handlerOf) < 100 {
		t.Fatalf("only %d tool registrations were read: the reader has stopped reading", len(handlerOf))
	}

	reached := map[string]bool{}
	var walk func(string)
	walk = func(fn string) {
		if reached[fn] || strings.HasPrefix(fn, "register") || fn == "handleUniversalTool" {
			return
		}
		reached[fn] = true
		for _, n := range names(funcs[fn].Body) {
			walk(n)
		}
	}
	routers := 0
	for name := range funcs {
		if strings.HasPrefix(name, "route") {
			routers++
			walk(name)
		}
	}
	if routers < 20 {
		t.Fatalf("only %d route functions were found", routers)
	}

	// The exceptions, each with its reason. A new name here has to be argued.
	another := map[string]string{
		"GetTextPool": "i18n op=text_pool answers the same question through handleTextsGet",
	}
	var missing []string
	for tool, h := range handlerOf {
		if tool == "SAP" || reached[h] {
			continue
		}
		if _, ok := another[tool]; ok {
			continue
		}
		missing = append(missing, tool+" ("+h+")")
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("registered as a tool, but no SAP() action reaches it:\n  %s", strings.Join(missing, "\n  "))
	}
	for tool := range another {
		if h, ok := handlerOf[tool]; ok && reached[h] {
			t.Errorf("%s is reachable now: take it off the list of exceptions", tool)
		}
	}
}
