package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
)

// derivedCardModule returns a module that registers one derived card type.
func derivedCardModule(cardType string) ext.Module {
	return testModule{name: "derivmod", reg: func(r *ext.Registry) error {
		r.DerivedKind(ext.DerivedKind{SourceKind: "derivmod_kind", SourceName: "derivmod", CardType: cardType})
		return nil
	}}
}

// TestBundleCheckRefusesDerivedCardType checks that `bundle check` passes the derived card
// types of the enabled modules to the catalog: a custom card type with such an id is an error.
// Without the module the same bundle is clean.
//
// @created-by T062
// @spec FR-020
func TestBundleCheckRefusesDerivedCardType(t *testing.T) {
	files := bundleCheckFiles()
	files["card-types/derivmod-card.yaml"] = "version: 1\nid: derivmod-card\ndescription: A custom type.\n"

	code, stdout, stderr := runBundleCheck(t, files, []ext.Module{derivedCardModule("derivmod-card")}, "check")
	if code != ExitFailure {
		t.Fatalf("exit = %d, want %d; stdout %q stderr %q", code, ExitFailure, stdout, stderr)
	}
	if !strings.Contains(stdout, `card type id "derivmod-card" is reserved`) {
		t.Errorf("stdout = %q, want the reserved card type problem", stdout)
	}

	code, stdout, stderr = runBundleCheck(t, files, nil, "check")
	if code != ExitOK {
		t.Errorf("without the module: exit = %d, want 0; stdout %q stderr %q", code, stdout, stderr)
	}
}

// TestProfileRunnerRefusesDerivedCardType checks that the profile runner passes its reserved
// card types to the catalog load: the custom type is not in the catalog of the runner.
//
// @created-by T062
// @spec FR-020
func TestProfileRunnerRefusesDerivedCardType(t *testing.T) {
	root := profilesCopyFixture(t)
	if err := os.MkdirAll(filepath.Join(root, "card-types"), 0o700); err != nil {
		t.Fatal(err)
	}
	typeFile := filepath.Join(root, "card-types", "derivmod-card.yaml")
	if err := os.WriteFile(typeFile, []byte("version: 1\nid: derivmod-card\ndescription: A custom type.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := newProfileRunner(newFakeExportClock(), root, discardLog())
	r.reserved = []string{"derivmod-card"}
	r.reload(t.Context())
	st := r.state.Load()
	if st == nil {
		t.Fatal("no catalog after reload")
	}
	if _, ok := st.catalog.Types["derivmod-card"]; ok {
		t.Error("the reserved derived card type is in the catalog")
	}

	plain := newProfileRunner(newFakeExportClock(), root, discardLog())
	plain.reload(t.Context())
	if _, ok := plain.state.Load().catalog.Types["derivmod-card"]; !ok {
		t.Error("without reserved types the custom type must load; the test checks nothing")
	}
}
