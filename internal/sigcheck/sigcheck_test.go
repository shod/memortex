package sigcheck

import (
	"go/ast"
	"go/parser"
	"go/types"
	"strings"
	"testing"
)

// TestCheckerFindsInternalTypes keeps the gate fail-closed: a package that exposes an internal
// type in every kind of position must give a report for each position.
//
// @created-by T037
// @spec FR-005
// @spec FR-019
func TestCheckerFindsInternalTypes(t *testing.T) {
	const src = `package leakfixture

import "github.com/shod/memortex/internal/logging"

type Box[T any] struct{ V T }

type Holder struct {
	Public logging.Secret
	hidden logging.Secret
}

type Iface interface {
	Get() logging.Secret
}

type Method struct{}

func (*Method) Pointer() logging.Secret { return logging.Secret("") }

type Clean struct{}

func (Clean) Fine() int { return 0 }

var Var logging.Secret

var Fn func(map[string][]*logging.Secret)

func Param(v logging.Secret)       {}
func Result() *logging.Secret      { return nil }
func Generic(b Box[logging.Secret]) {}
func Clear(x int) string          { return "" }

type hiddenType struct{}

func (hiddenType) Exposed() logging.Secret { return logging.Secret("") }

func NewHidden() hiddenType { return hiddenType{} }

type cleanHidden struct{}

func (cleanHidden) Fine() int { return 0 }

func NewCleanHidden() *cleanHidden { return nil }
`
	file, err := parser.ParseFile(sharedFset, "leak.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg := types.Config{Importer: sharedImporter{}}
	pkg, err := cfg.Check(ModulePath+"/ext/leakfixture", sharedFset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatalf("check fixture: %v", err)
	}
	got := Format(CheckPackage(pkg))
	for _, ident := range []string{"Holder", "Iface", "Method.Pointer", "Var", "Fn", "Param", "Result", "Generic", "hiddenType.Exposed"} {
		if !strings.Contains(got, "leakfixture."+ident+": type "+ModulePath+"/internal/logging.Secret") {
			t.Errorf("leak in %s not reported; report:\n%s", ident, got)
		}
	}
	for _, ident := range []string{"Clean", "Clear", "hidden", "cleanHidden", "NewCleanHidden"} {
		if strings.Contains(got, "leakfixture."+ident+":") || strings.Contains(got, "leakfixture."+ident+".") {
			t.Errorf("clean identifier %s reported:\n%s", ident, got)
		}
	}
}

// TestCheckFailsOnMissingPackage proves that a load error is an error, not a pass.
//
// @created-by T037
func TestCheckFailsOnMissingPackage(t *testing.T) {
	if _, err := Check(ModulePath + "/pkg/doesnotexist"); err == nil {
		t.Fatal("Check of a missing package returned no error")
	}
}

func TestIsInternalPath(t *testing.T) {
	for path, want := range map[string]bool{
		ModulePath + "/internal/app": true,
		"internal/foo":               true,
		ModulePath + "/pkg/redact":   false,
		ModulePath + "/ext":          false,
		"net/http":                   false,
	} {
		if got := isInternalPath(path); got != want {
			t.Errorf("isInternalPath(%q) = %v, want %v", path, got, want)
		}
	}
}
