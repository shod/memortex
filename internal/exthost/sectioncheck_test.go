package exthost

import (
	"context"
	"errors"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
)

// checkHost builds a host with one module that registers the section "ex".
func checkHost(t *testing.T, load func(ctx context.Context, d ext.Daemon, in ext.BundleLoad) error) *Host {
	t.Helper()
	h, err := Build([]ext.Module{mod("m", func(r *ext.Registry) {
		r.BundleSection(ext.BundleSection{Folder: "ex", Load: load})
	})}, config.Config{}, CoreNames{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return h
}

// TestCheckSectionsDryRun checks that Load gets a daemon that refuses every store call, and that
// the limit problems of the core come back with their position.
//
// @created-by T032
// @spec FR-019
func TestCheckSectionsDryRun(t *testing.T) {
	root := t.TempDir()
	writeSectionFile(t, root, "ex/a.yaml", "a: 1\n")
	writeSectionFile(t, root, "ex/sub/b.yaml", "b: 1\n")
	var writeErr, readErr, cardsErr, scopeErr error
	h := checkHost(t, func(ctx context.Context, d ext.Daemon, _ ext.BundleLoad) error {
		writeErr = d.Write(ctx, func(ext.Tx) error { return nil })
		readErr = d.Read(ctx, func(ext.Queryer) error { return nil })
		_, cardsErr = d.Cards().ByIDs(ctx, []int64{1})
		_, scopeErr = d.Scope().State(ctx)
		d.Publish("nothing", nil)
		d.Wake("nothing")
		return nil
	})
	res := h.CheckSections(t.Context(), root)
	for name, err := range map[string]error{"Write": writeErr, "Read": readErr, "Cards": cardsErr, "Scope": scopeErr} {
		if !errors.Is(err, errDryRun) {
			t.Errorf("%s error = %v, want the dry run error", name, err)
		}
	}
	if len(res.Folders) != 1 || res.Folders[0] != "ex" {
		t.Errorf("folders = %v, want [ex]", res.Folders)
	}
	want := SectionProblem{Module: "m", Folder: "ex", File: "ex/sub", Line: 1, Column: 1, Message: "nested folder is ignored", Warning: true}
	if len(res.Problems) != 1 || res.Problems[0] != want {
		t.Errorf("problems = %+v, want [%+v]", res.Problems, want)
	}
}

// TestCheckSectionsLoadFailure checks that an error and a panic of Load are error-level problems
// with a fixed message.
//
// @created-by T032
// @spec FR-019
func TestCheckSectionsLoadFailure(t *testing.T) {
	root := t.TempDir()
	writeSectionFile(t, root, "ex/a.yaml", "a: 1\n")
	cases := map[string]struct {
		load func(context.Context, ext.Daemon, ext.BundleLoad) error
		want string
	}{
		"error": {func(context.Context, ext.Daemon, ext.BundleLoad) error { return errors.New("TOPSECRET") }, "section load failed"},
		"safe": {func(context.Context, ext.Daemon, ext.BundleLoad) error {
			return &ext.SafeError{Err: errors.New("x"), Text: "bad file"}
		}, "section load failed: bad file"},
		"panic": {func(context.Context, ext.Daemon, ext.BundleLoad) error { panic("TOPSECRET") }, "section load panicked"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res := checkHost(t, c.load).CheckSections(t.Context(), root)
			if len(res.Problems) != 1 || res.Problems[0].Warning || res.Problems[0].Message != c.want {
				t.Errorf("problems = %+v, want one error problem %q", res.Problems, c.want)
			}
		})
	}
}

// TestCheckSectionsNoBundle checks that an empty bundle path does not call Load.
//
// @created-by T032
func TestCheckSectionsNoBundle(t *testing.T) {
	called := false
	h := checkHost(t, func(context.Context, ext.Daemon, ext.BundleLoad) error { called = true; return nil })
	res := h.CheckSections(t.Context(), "")
	if called || len(res.Problems) != 0 || len(res.Folders) != 1 {
		t.Errorf("called = %v, result = %+v", called, res)
	}
	var nilHost *Host
	if got := nilHost.CheckSections(t.Context(), "x"); len(got.Folders) != 0 {
		t.Errorf("nil host result = %+v", got)
	}
}
