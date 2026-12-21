package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// deliberatelyUnregistered names the events a package emits that main.go
// does not register, each with the reason. It is empty: every event goes
// through RegisterEvent so that Wails checks its payload type.
var deliberatelyUnregistered = map[string]string{}

// A name main.go does not register reaches the window with no type check,
// and a registration nobody emits is a listener that never fires: either is
// a renamed constant or a typo in main.go. The collector follows the shapes
// the packages really use: a call
// through Event.Emit or through anything of the emitter type
// func(string, any), with the name given as a literal, a constant of the
// package or of an imported one, a local variable, a function returning
// constants, or a parameter that a helper forwards.
func TestEveryEmittedEventIsRegisteredAndEveryRegisteredOneEmitted(t *testing.T) {
	tree := parseEventTree(t)
	emitted, problems := tree.emittedEvents()
	for _, p := range problems {
		t.Error(p)
	}
	registered := tree.registeredEvents(t)

	if len(emitted) < 90 {
		t.Fatalf("collected %d emitted events, want at least 90: the collector lost a shape the packages use", len(emitted))
	}
	for _, known := range []string{"download:completed", "install:updated", "playlog:recorded", "launcher:release_notes", "chat:open"} {
		if _, ok := emitted[known]; !ok {
			t.Errorf("%q is not among the collected events", known)
		}
	}

	for _, name := range sortedKeys(emitted) {
		_, exempt := deliberatelyUnregistered[name]
		_, ok := registered[name]
		switch {
		case !ok && !exempt:
			t.Errorf("%q is emitted at %s but main.go does not register it", name, strings.Join(emitted[name].sites, ", "))
		case ok && exempt:
			t.Errorf("%q is registered at %s: drop it from deliberatelyUnregistered", name, registered[name])
		}
	}
	for _, name := range sortedKeys(registered) {
		if _, ok := emitted[name]; !ok {
			t.Errorf("main.go registers %q at %s but no package emits it", name, registered[name])
		}
	}
	for name := range deliberatelyUnregistered {
		if _, ok := emitted[name]; !ok {
			t.Errorf("deliberatelyUnregistered names %q, which nothing emits", name)
		}
	}
}

// Every type main.go registers is a value, and Wails compares the type
// exactly: an address taken at the emitter silences the event.
func TestEmittersSendValuesNotPointers(t *testing.T) {
	tree := parseEventTree(t)
	emitted, problems := tree.emittedEvents()
	for _, p := range problems {
		t.Error(p)
	}
	for _, name := range sortedKeys(emitted) {
		for _, site := range emitted[name].pointers {
			t.Errorf("%q is emitted with a pointer at %s; main.go registers a value", name, site)
		}
	}
}

type goFile struct {
	path    string
	syntax  *ast.File
	pkg     *goPackage
	imports map[string]string
}

type goPackage struct {
	dir     string
	files   []*goFile
	consts  map[string]valueDef
	vars    map[string]valueDef
	funcs   map[string]*ast.FuncDecl
	methods map[string][]*ast.FuncDecl
	fields  map[string]bool
}

type valueDef struct {
	file  *goFile
	value ast.Expr
}

type eventTree struct {
	fset *token.FileSet
	pkgs map[string]*goPackage
}

type eventUses struct {
	sites    []string
	pointers []string
}

type sinkKey struct {
	dir      string
	selector bool
	name     string
}

func parseEventTree(t *testing.T) *eventTree {
	t.Helper()
	tree := &eventTree{fset: token.NewFileSet(), pkgs: map[string]*goPackage{}}
	root, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range root {
		tree.parse(t, ".", path)
	}
	err = filepath.WalkDir("internal", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			tree.parse(t, filepath.Dir(path), path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.pkgs) < 20 {
		t.Fatalf("parsed %d packages, want the root and internal/**", len(tree.pkgs))
	}
	return tree
}

func (tree *eventTree) parse(t *testing.T, dir, path string) {
	t.Helper()
	if strings.HasSuffix(path, "_test.go") {
		return
	}
	syntax, err := parser.ParseFile(tree.fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	pkg := tree.pkgs[dir]
	if pkg == nil {
		pkg = &goPackage{
			dir: dir, consts: map[string]valueDef{}, vars: map[string]valueDef{},
			funcs: map[string]*ast.FuncDecl{}, methods: map[string][]*ast.FuncDecl{}, fields: map[string]bool{},
		}
		tree.pkgs[dir] = pkg
	}
	file := &goFile{path: path, syntax: syntax, pkg: pkg, imports: map[string]string{}}
	pkg.files = append(pkg.files, file)
	for _, spec := range syntax.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatalf("%s: import %s: %v", path, spec.Path.Value, err)
		}
		rel, local := strings.CutPrefix(importPath, "typhon/")
		if !local {
			continue
		}
		name := filepath.Base(rel)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		file.imports[name] = filepath.FromSlash(rel)
	}
	for _, decl := range syntax.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				pkg.funcs[d.Name.Name] = d
			} else {
				pkg.methods[d.Name.Name] = append(pkg.methods[d.Name.Name], d)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for i, name := range s.Names {
						if i >= len(s.Values) {
							continue
						}
						if d.Tok == token.CONST {
							pkg.consts[name.Name] = valueDef{file: file, value: s.Values[i]}
						} else {
							pkg.vars[name.Name] = valueDef{file: file, value: s.Values[i]}
						}
					}
				case *ast.TypeSpec:
					if st, ok := s.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							if fn, ok := field.Type.(*ast.FuncType); ok && emitterSignature(fn) {
								for _, name := range field.Names {
									pkg.fields[name.Name] = true
								}
							}
						}
					}
				}
			}
		}
	}
}

// emitterSignature is func(name string, data any), the shape of every
// helper that hands a name and a payload on to Event.Emit.
func emitterSignature(fn *ast.FuncType) bool {
	if fn.Results != nil && len(fn.Results.List) > 0 {
		return false
	}
	var types []ast.Expr
	for _, field := range fn.Params.List {
		for range max(1, len(field.Names)) {
			types = append(types, field.Type)
		}
	}
	if len(types) != 2 {
		return false
	}
	first, ok := types[0].(*ast.Ident)
	if !ok || first.Name != "string" {
		return false
	}
	switch second := types[1].(type) {
	case *ast.Ident:
		return second.Name == "any"
	case *ast.InterfaceType:
		return len(second.Methods.List) == 0
	}
	return false
}

// paramAt returns the name and position of the parameter called name.
func paramAt(fn *ast.FuncType, name string) (int, bool) {
	i := 0
	for _, field := range fn.Params.List {
		if len(field.Names) == 0 {
			i++
			continue
		}
		for _, n := range field.Names {
			if n.Name == name {
				return i, true
			}
			i++
		}
	}
	return 0, false
}

func funcType(n ast.Node) *ast.FuncType {
	switch f := n.(type) {
	case *ast.FuncDecl:
		return f.Type
	case *ast.FuncLit:
		return f.Type
	}
	return nil
}

func funcBody(n ast.Node) *ast.BlockStmt {
	switch f := n.(type) {
	case *ast.FuncDecl:
		return f.Body
	case *ast.FuncLit:
		return f.Body
	}
	return nil
}

// walk visits every call of the package with the chain of nodes above it.
func (tree *eventTree) walk(pkg *goPackage, visit func(file *goFile, stack []ast.Node, call *ast.CallExpr)) {
	for _, file := range pkg.files {
		var stack []ast.Node
		ast.Inspect(file.syntax, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if call, ok := n.(*ast.CallExpr); ok {
				visit(file, stack, call)
			}
			stack = append(stack, n)
			return true
		})
	}
}

func (tree *eventTree) pos(n ast.Node) string {
	p := tree.fset.Position(n.Pos())
	return fmt.Sprintf("%s:%d", filepath.ToSlash(p.Filename), p.Line)
}

// forward is a parameter that carries the event name into a sink: the
// function it belongs to is a sink in turn.
type forward struct {
	fn    ast.Node
	index int
}

type resolution struct {
	names    []string
	forwards []forward
}

var errUnresolved = errors.New("the event name is not a literal, a constant, a local variable, a function of constants or a forwarded parameter")

func (tree *eventTree) resolve(file *goFile, stack []ast.Node, expr ast.Expr, depth int) (resolution, error) {
	if depth > 8 {
		return resolution{}, errUnresolved
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return resolution{}, errUnresolved
		}
		value, err := strconv.Unquote(e.Value)
		if err != nil {
			return resolution{}, err
		}
		return resolution{names: []string{value}}, nil
	case *ast.ParenExpr:
		return tree.resolve(file, stack, e.X, depth+1)
	case *ast.Ident:
		return tree.resolveIdent(file, stack, e.Name, depth)
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		if !ok {
			return resolution{}, errUnresolved
		}
		other := tree.pkgs[file.imports[x.Name]]
		if other == nil {
			return resolution{}, errUnresolved
		}
		value, ok := tree.constValue(other, e.Sel.Name, depth+1)
		if !ok {
			return resolution{}, errUnresolved
		}
		return resolution{names: []string{value}}, nil
	case *ast.CallExpr:
		callee, ok := e.Fun.(*ast.Ident)
		if !ok {
			return resolution{}, errUnresolved
		}
		fn := file.pkg.funcs[callee.Name]
		if fn == nil {
			return resolution{}, errUnresolved
		}
		return tree.resolveReturns(fn, depth+1)
	}
	return resolution{}, errUnresolved
}

func (tree *eventTree) resolveIdent(file *goFile, stack []ast.Node, name string, depth int) (resolution, error) {
	for i := len(stack) - 1; i >= 0; i-- {
		fn := funcType(stack[i])
		if fn == nil {
			continue
		}
		if index, ok := paramAt(fn, name); ok {
			return resolution{forwards: []forward{{fn: stack[i], index: index}}}, nil
		}
		values, found := localValues(funcBody(stack[i]), name)
		if !found {
			continue
		}
		var out resolution
		for _, v := range values {
			r, err := tree.resolve(file, stack[:i+1], v, depth+1)
			if err != nil {
				return resolution{}, err
			}
			out.names = append(out.names, r.names...)
			out.forwards = append(out.forwards, r.forwards...)
		}
		return out, nil
	}
	if value, ok := tree.constValue(file.pkg, name, depth+1); ok {
		return resolution{names: []string{value}}, nil
	}
	return resolution{}, errUnresolved
}

// localValues gathers what a function assigns to a local variable or
// constant, outside the function literals nested in it.
func localValues(body *ast.BlockStmt, name string) ([]ast.Expr, bool) {
	if body == nil {
		return nil, false
	}
	var values []ast.Expr
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			for i, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Name == name {
					found = true
					if len(s.Lhs) == len(s.Rhs) {
						values = append(values, s.Rhs[i])
					} else {
						values = append(values, &ast.BadExpr{})
					}
				}
			}
		case *ast.ValueSpec:
			for i, id := range s.Names {
				if id.Name == name {
					found = true
					if i < len(s.Values) {
						values = append(values, s.Values[i])
					}
				}
			}
		}
		return true
	})
	return values, found
}

func (tree *eventTree) resolveReturns(fn *ast.FuncDecl, depth int) (resolution, error) {
	if fn.Body == nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
		return resolution{}, errUnresolved
	}
	file := tree.fileOf(fn)
	var out resolution
	var failure error
	stack := []ast.Node{fn}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if failure != nil {
			return false
		}
		switch s := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(s.Results) != 1 {
				failure = errUnresolved
				return false
			}
			r, err := tree.resolve(file, stack, s.Results[0], depth+1)
			if err != nil || len(r.forwards) > 0 {
				failure = errUnresolved
				return false
			}
			out.names = append(out.names, r.names...)
		}
		return true
	})
	if failure != nil {
		return resolution{}, failure
	}
	return out, nil
}

func (tree *eventTree) fileOf(n ast.Node) *goFile {
	for _, pkg := range tree.pkgs {
		for _, file := range pkg.files {
			if file.syntax.Pos() <= n.Pos() && n.End() <= file.syntax.End() {
				return file
			}
		}
	}
	return nil
}

func (tree *eventTree) constValue(pkg *goPackage, name string, depth int) (string, bool) {
	def, ok := pkg.consts[name]
	if !ok || depth > 8 {
		return "", false
	}
	switch v := def.value.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(v.Value)
		return value, err == nil
	case *ast.Ident:
		return tree.constValue(pkg, v.Name, depth+1)
	case *ast.SelectorExpr:
		x, ok := v.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		other := tree.pkgs[def.file.imports[x.Name]]
		if other == nil {
			return "", false
		}
		return tree.constValue(other, v.Sel.Name, depth+1)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		left, ok := tree.constOperand(def.file, v.X, depth+1)
		if !ok {
			return "", false
		}
		right, ok := tree.constOperand(def.file, v.Y, depth+1)
		return left + right, ok
	}
	return "", false
}

func (tree *eventTree) constOperand(file *goFile, expr ast.Expr, depth int) (string, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		value, err := strconv.Unquote(v.Value)
		return value, err == nil
	case *ast.Ident:
		return tree.constValue(file.pkg, v.Name, depth)
	}
	return "", false
}

// sinkIndex says whether a call hands an event name on, and in which
// argument. Base sinks have the emitter shape and take the name first;
// derived sinks are helpers found forwarding one of their parameters.
func (tree *eventTree) sinkIndex(file *goFile, stack []ast.Node, call *ast.CallExpr, derived map[sinkKey]int) (index int, base, ok bool) {
	pkg := file.pkg
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if i, ok := derived[sinkKey{dir: pkg.dir, name: fun.Name}]; ok {
			return i, false, true
		}
		for i := len(stack) - 1; i >= 0; i-- {
			fn := funcType(stack[i])
			if fn == nil {
				continue
			}
			if at, ok := paramAt(fn, fun.Name); ok {
				return 0, true, emitterSignature(paramFuncType(fn, at))
			}
		}
		if fn := pkg.funcs[fun.Name]; fn != nil && emitterSignature(fn.Type) {
			return 0, true, true
		}
		// A swappable emitter may start as an imported function. Resolve
		// its import in the declaration file, even for calls in other files.
		def := pkg.vars[fun.Name]
		switch init := def.value.(type) {
		case *ast.FuncLit:
			return 0, true, emitterSignature(init.Type)
		case *ast.SelectorExpr:
			if alias, ok := init.X.(*ast.Ident); ok {
				owner := tree.pkgs[def.file.imports[alias.Name]]
				if owner != nil {
					fn := owner.funcs[init.Sel.Name]
					return 0, true, fn != nil && emitterSignature(fn.Type)
				}
			}
		}
	case *ast.SelectorExpr:
		if inner, ok := fun.X.(*ast.SelectorExpr); ok && inner.Sel.Name == "Event" && fun.Sel.Name == "Emit" {
			return 0, true, true
		}
		if x, ok := fun.X.(*ast.Ident); ok {
			if dir, imported := file.imports[x.Name]; imported {
				other := tree.pkgs[dir]
				if other == nil {
					return 0, false, false
				}
				if i, ok := derived[sinkKey{dir: dir, name: fun.Sel.Name}]; ok {
					return i, false, true
				}
				if fn := other.funcs[fun.Sel.Name]; fn != nil && emitterSignature(fn.Type) {
					return 0, true, true
				}
				return 0, false, false
			}
		}
		if i, ok := derived[sinkKey{dir: pkg.dir, selector: true, name: fun.Sel.Name}]; ok {
			return i, false, true
		}
		if pkg.fields[fun.Sel.Name] {
			return 0, true, true
		}
		for _, m := range pkg.methods[fun.Sel.Name] {
			if emitterSignature(m.Type) {
				return 0, true, true
			}
		}
	}
	return 0, false, false
}

// paramFuncType is the type of a function parameter, or a type no emitter
// has when the parameter is not a function.
func paramFuncType(fn *ast.FuncType, index int) *ast.FuncType {
	i := 0
	for _, field := range fn.Params.List {
		for range max(1, len(field.Names)) {
			if i == index {
				if ft, ok := field.Type.(*ast.FuncType); ok {
					return ft
				}
			}
			i++
		}
	}
	return &ast.FuncType{Params: &ast.FieldList{}}
}

// bindingOf names the sink a forwarding function becomes: a declared
// function or method by its name, a literal by what it is assigned to.
func bindingOf(dir string, stack []ast.Node, fn ast.Node) (sinkKey, bool) {
	if decl, ok := fn.(*ast.FuncDecl); ok {
		return sinkKey{dir: dir, selector: decl.Recv != nil, name: decl.Name.Name}, true
	}
	at := slices.Index(stack, fn)
	if at < 1 {
		return sinkKey{}, false
	}
	switch parent := stack[at-1].(type) {
	case *ast.KeyValueExpr:
		if key, ok := parent.Key.(*ast.Ident); ok {
			return sinkKey{dir: dir, selector: true, name: key.Name}, true
		}
	case *ast.AssignStmt:
		for i, rhs := range parent.Rhs {
			if rhs != fn || i >= len(parent.Lhs) {
				continue
			}
			switch lhs := parent.Lhs[i].(type) {
			case *ast.Ident:
				return sinkKey{dir: dir, name: lhs.Name}, true
			case *ast.SelectorExpr:
				return sinkKey{dir: dir, selector: true, name: lhs.Sel.Name}, true
			}
		}
	case *ast.ValueSpec:
		for i, v := range parent.Values {
			if v == fn && i < len(parent.Names) {
				return sinkKey{dir: dir, name: parent.Names[i].Name}, true
			}
		}
	}
	return sinkKey{}, false
}

// emittedEvents follows every event name to the call that emits it. The
// sinks a forwarding helper adds are found in rounds until none is new.
func (tree *eventTree) emittedEvents() (map[string]*eventUses, []string) {
	derived := map[sinkKey]int{}
	for {
		emitted := map[string]*eventUses{}
		var problems []string
		grew := false
		for _, dir := range sortedKeys(tree.pkgs) {
			pkg := tree.pkgs[dir]
			tree.walk(pkg, func(file *goFile, stack []ast.Node, call *ast.CallExpr) {
				index, base, ok := tree.sinkIndex(file, stack, call, derived)
				if !ok || index >= len(call.Args) {
					return
				}
				r, err := tree.resolve(file, stack, call.Args[index], 0)
				if err != nil {
					problems = append(problems, fmt.Sprintf("%s: %v", tree.pos(call), err))
					return
				}
				for _, fw := range r.forwards {
					fn := funcType(fw.fn)
					if fw.index == 0 && emitterSignature(fn) {
						continue
					}
					key, named := bindingOf(dir, stack, fw.fn)
					if !named {
						problems = append(problems, fmt.Sprintf("%s: the event name comes from a parameter of an unnamed function", tree.pos(call)))
						continue
					}
					if _, known := derived[key]; !known {
						derived[key] = fw.index
						grew = true
					}
				}
				site := tree.pos(call)
				for _, name := range r.names {
					uses := emitted[name]
					if uses == nil {
						uses = &eventUses{}
						emitted[name] = uses
					}
					uses.sites = append(uses.sites, site)
					if base && len(call.Args) > 1 {
						if u, ok := call.Args[1].(*ast.UnaryExpr); ok && u.Op == token.AND {
							uses.pointers = append(uses.pointers, site)
						}
					}
				}
			})
		}
		if !grew {
			return emitted, problems
		}
	}
}

// registeredEvents reads the application.RegisterEvent[T](name) calls of
// main.go, with the name as a literal or a constant of any package.
func (tree *eventTree) registeredEvents(t *testing.T) map[string]string {
	t.Helper()
	root := tree.pkgs["."]
	var mainGo *goFile
	for _, file := range root.files {
		if file.path == "main.go" {
			mainGo = file
		}
	}
	if mainGo == nil {
		t.Fatal("main.go not parsed")
	}
	registered := map[string]string{}
	var stack []ast.Node
	ast.Inspect(mainGo.syntax, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		defer func() { stack = append(stack, n) }()
		call, ok := n.(*ast.CallExpr)
		if !ok || !isRegisterEvent(call.Fun) {
			return true
		}
		if len(call.Args) != 1 {
			t.Errorf("%s: RegisterEvent with %d arguments", tree.pos(call), len(call.Args))
			return true
		}
		if _, literal := call.Args[0].(*ast.BasicLit); literal {
			t.Errorf("%s: register the issuing package's event constant", tree.pos(call))
		}
		r, err := tree.resolve(mainGo, stack, call.Args[0], 0)
		if err != nil || len(r.names) != 1 || len(r.forwards) > 0 {
			t.Errorf("%s: the registered name is not a constant: %v", tree.pos(call), err)
			return true
		}
		if at, twice := registered[r.names[0]]; twice {
			t.Errorf("%q is registered at %s and again at %s", r.names[0], at, tree.pos(call))
		}
		registered[r.names[0]] = tree.pos(call)
		return true
	})
	if len(registered) < 90 {
		t.Fatalf("read %d registrations in main.go, want at least 90", len(registered))
	}
	return registered
}

func isRegisterEvent(fun ast.Expr) bool {
	var x ast.Expr
	switch f := fun.(type) {
	case *ast.IndexExpr:
		x = f.X
	case *ast.IndexListExpr:
		x = f.X
	default:
		return false
	}
	sel, ok := x.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "RegisterEvent" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "application"
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
