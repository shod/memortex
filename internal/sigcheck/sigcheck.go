// Package sigcheck is the shared signature gate for the public packages (FR-005, FR-019).
// It finds exported identifiers whose signature uses a type from an internal/ package.
// Only tests use it.
package sigcheck

import (
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"sort"
	"strings"
	"sync"
)

// ModulePath is the Go module path of the repository.
const ModulePath = "github.com/shod/memortex"

// Leak is one exported identifier whose signature uses an internal type.
//
// @created-by T037
// @spec FR-005
type Leak struct {
	// Package is the import path of the checked package.
	Package string
	// Ident is the exported identifier, "Name" or "Type.Method".
	Ident string
	// Type is the internal type that the signature uses, as "path.Name".
	Type string
}

// String returns the report line "pkg.Ident: type path.Name".
//
// @created-by T037
func (l Leak) String() string {
	return fmt.Sprintf("%s.%s: type %s", l.Package, l.Ident, l.Type)
}

var (
	sharedMu   sync.Mutex
	sharedImp  types.Importer
	sharedFset = token.NewFileSet()
)

// importerLocked returns the source importer of this process. It caches every type-checked
// package, so one test run pays once for a large dependency such as internal/app. The caller
// must hold sharedMu, because the importer is not safe for concurrent use.
//
// @created-by T037
func importerLocked() types.Importer {
	if sharedImp == nil {
		sharedImp = importer.ForCompiler(sharedFset, "source", nil)
	}
	return sharedImp
}

// Import type-checks the package with the shared source importer.
//
// @created-by T037
func Import(importPath string) (*types.Package, error) {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	return importerLocked().Import(importPath)
}

// sharedImporter adapts the shared importer to types.Importer with the lock held per call.
type sharedImporter struct{}

func (sharedImporter) Import(path string) (*types.Package, error) { return Import(path) }

// Check loads the package at importPath and returns its leaks. It fails when the package
// has an empty scope: such a gate would pass for no reason.
//
// @created-by T037
// @spec FR-005
func Check(importPath string) ([]Leak, error) {
	pkg, err := Import(importPath)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", importPath, err)
	}
	if pkg.Scope().Len() == 0 {
		return nil, fmt.Errorf("package %s has an empty scope: the gate would pass for no reason", importPath)
	}
	return CheckPackage(pkg), nil
}

// CheckAll runs Check for each import path and joins the leaks.
//
// @created-by T037
func CheckAll(importPaths ...string) ([]Leak, error) {
	var all []Leak
	for _, p := range importPaths {
		leaks, err := Check(p)
		if err != nil {
			return nil, err
		}
		all = append(all, leaks...)
	}
	return all, nil
}

// Format returns the leaks as lines, one for each leak.
//
// @created-by T037
func Format(leaks []Leak) string {
	lines := make([]string, len(leaks))
	for i, l := range leaks {
		lines[i] = l.String()
	}
	return strings.Join(lines, "\n  ")
}

// CheckPackage returns the leaks of an already type-checked package, sorted by report line.
//
// @created-by T037
// @spec FR-005
func CheckPackage(pkg *types.Package) []Leak {
	w := &walker{pkg: pkg, seen: map[types.Type]bool{}, found: map[Leak]bool{}}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		obj := scope.Lookup(name)
		if !obj.Exported() {
			continue
		}
		w.object(obj)
	}
	out := make([]Leak, 0, len(w.found))
	for l := range w.found {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// isInternalPath reports whether an import path has an internal/ element.
func isInternalPath(path string) bool {
	return strings.HasPrefix(path, "internal/") ||
		strings.HasSuffix(path, "/internal") ||
		strings.Contains(path, "/internal/")
}

type walker struct {
	pkg   *types.Package
	seen  map[types.Type]bool
	found map[Leak]bool
	// ident is the exported identifier that the walker is checking now.
	ident string
}

func (w *walker) object(obj types.Object) {
	w.ident = obj.Name()
	switch o := obj.(type) {
	case *types.TypeName:
		if o.IsAlias() {
			w.typ(o.Type())
			return
		}
		named, ok := o.Type().(*types.Named)
		if !ok {
			w.typ(o.Type())
			return
		}
		w.typ(named.Underlying())
		w.methods(o.Name(), types.NewMethodSet(types.NewPointer(named)))
		w.seen[named] = true
	default:
		// Func, Var and Const: the type holds every part of the signature.
		w.typ(obj.Type())
	}
}

// methods checks the exported methods of a named type (value and pointer receivers).
func (w *walker) methods(typeName string, ms *types.MethodSet) {
	for i := 0; i < ms.Len(); i++ {
		fn := ms.At(i).Obj()
		if !fn.Exported() {
			continue
		}
		w.ident = typeName + "." + fn.Name()
		w.typ(fn.Type())
	}
}

func (w *walker) typ(t types.Type) {
	if t == nil {
		return
	}
	if alias, ok := t.(*types.Alias); ok {
		w.typ(types.Unalias(alias))
		return
	}
	switch t := t.(type) {
	case *types.Basic:
	case *types.Named:
		if p := t.Obj().Pkg(); p != nil && isInternalPath(p.Path()) {
			w.found[Leak{Package: w.pkg.Path(), Ident: w.ident, Type: p.Path() + "." + t.Obj().Name()}] = true
		}
		// An unexported type of the checked package can still reach a caller through an
		// exported function. Its exported methods and fields are then part of the surface.
		if t.Obj().Pkg() == w.pkg && !t.Obj().Exported() && !w.seen[t] {
			w.seen[t] = true
			w.typ(t.Underlying())
			w.methods(t.Obj().Name(), types.NewMethodSet(types.NewPointer(t)))
		}
		args := t.TypeArgs()
		for i := 0; i < args.Len(); i++ {
			w.typ(args.At(i))
		}
	case *types.Pointer:
		w.typ(t.Elem())
	case *types.Slice:
		w.typ(t.Elem())
	case *types.Array:
		w.typ(t.Elem())
	case *types.Chan:
		w.typ(t.Elem())
	case *types.Map:
		w.typ(t.Key())
		w.typ(t.Elem())
	case *types.Signature:
		w.tuple(t.Params())
		w.tuple(t.Results())
		if tp := t.TypeParams(); tp != nil {
			for i := 0; i < tp.Len(); i++ {
				w.typ(tp.At(i).Constraint())
			}
		}
	case *types.Struct:
		if w.seen[t] {
			return
		}
		w.seen[t] = true
		for i := 0; i < t.NumFields(); i++ {
			if f := t.Field(i); f.Exported() {
				w.typ(f.Type())
			}
		}
	case *types.Interface:
		if w.seen[t] {
			return
		}
		w.seen[t] = true
		for i := 0; i < t.NumMethods(); i++ {
			if m := t.Method(i); m.Exported() {
				w.typ(m.Type())
			}
		}
		for i := 0; i < t.NumEmbeddeds(); i++ {
			w.typ(t.EmbeddedType(i))
		}
	case *types.Union:
		for i := 0; i < t.Len(); i++ {
			w.typ(t.Term(i).Type())
		}
	case *types.TypeParam:
		w.typ(t.Constraint())
	}
}

func (w *walker) tuple(tu *types.Tuple) {
	for i := 0; i < tu.Len(); i++ {
		w.typ(tu.At(i).Type())
	}
}
