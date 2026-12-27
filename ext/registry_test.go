package ext_test

import (
	"context"
	"net/http"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shod/memortex/ext"
)

func newRegistry(t *testing.T) *ext.Registry {
	t.Helper()
	r, err := ext.NewRegistry("demo", nil)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return r
}

// @created-by T009
func TestRegistryStoresEachItem(t *testing.T) {
	r := newRegistry(t)
	noop := func(context.Context, ext.Daemon) error { return nil }

	r.LegacyConfig("cases")
	r.Tool(ext.Tool{Name: "t1"})
	r.Route(ext.Route{Method: "GET", Pattern: "/x", Handler: http.NotFoundHandler()})
	r.Command(ext.Command{Name: "c1"})
	r.Job(ext.Job{Name: "j1", Interval: time.Minute, Pause: ext.PauseRun})
	r.Migrations(ext.MigrationTrack{FS: fstest.MapFS{}, Dir: ".", Tables: []string{"a"}})
	r.DerivedKind(ext.DerivedKind{SourceKind: "k", SourceName: "n", CardType: "ct"})
	r.BundleSection(ext.BundleSection{Folder: "f"})
	r.EventType("ev")
	r.Status(ext.Status{})
	r.OnStart(noop)
	r.OnCardsStored(func(context.Context, ext.CardsStored) {})
	r.OnNoteStored(func(context.Context, ext.NoteStored) {})
	r.OnScopeApply(func(context.Context, ext.Tx, ext.ScopeChange) error { return nil })

	it := r.Items()
	if it.Module != "demo" {
		t.Errorf("module = %q", it.Module)
	}
	if len(it.LegacyConfigs) != 1 || it.LegacyConfigs[0] != "cases" {
		t.Errorf("legacy = %v", it.LegacyConfigs)
	}
	if len(it.Tools) != 1 || it.Tools[0].Name != "t1" {
		t.Errorf("tools = %v", it.Tools)
	}
	if len(it.Routes) != 1 || it.Routes[0].Pattern != "/x" {
		t.Errorf("routes = %v", it.Routes)
	}
	if len(it.Commands) != 1 || it.Commands[0].Name != "c1" {
		t.Errorf("commands = %v", it.Commands)
	}
	if len(it.Jobs) != 1 || it.Jobs[0].Pause != ext.PauseRun {
		t.Errorf("jobs = %v", it.Jobs)
	}
	if it.Migrations == nil || it.Migrations.Tables[0] != "a" {
		t.Errorf("migrations = %v", it.Migrations)
	}
	if len(it.DerivedKinds) != 1 || it.DerivedKinds[0].CardType != "ct" {
		t.Errorf("kinds = %v", it.DerivedKinds)
	}
	if len(it.BundleSections) != 1 || it.BundleSections[0].Folder != "f" {
		t.Errorf("sections = %v", it.BundleSections)
	}
	if len(it.EventTypes) != 1 || it.EventTypes[0] != "ev" {
		t.Errorf("events = %v", it.EventTypes)
	}
	if it.Status == nil {
		t.Error("status not stored")
	}
	if len(it.OnStart) != 1 || len(it.OnCardsStored) != 1 || len(it.OnNoteStored) != 1 || len(it.OnScopeApply) != 1 {
		t.Errorf("hooks = %d %d %d %d", len(it.OnStart), len(it.OnCardsStored), len(it.OnNoteStored), len(it.OnScopeApply))
	}
}

// @created-by T009
func TestRegistryItemsIsACopy(t *testing.T) {
	r := newRegistry(t)
	r.Tool(ext.Tool{Name: "t1"})
	it := r.Items()
	it.Tools[0].Name = "changed"
	if got := r.Items().Tools[0].Name; got != "t1" {
		t.Errorf("registry changed through Items: %q", got)
	}
}

// @created-by T009
func TestNewRegistryModuleName(t *testing.T) {
	for _, name := range []string{"workflows", "a", "a1_b"} {
		if _, err := ext.NewRegistry(name, nil); err != nil {
			t.Errorf("%q: unexpected error %v", name, err)
		}
	}
	for _, name := range []string{"", "Workflows", "1abc", "a-b", "a b", "_a", "ä"} {
		if _, err := ext.NewRegistry(name, nil); err == nil {
			t.Errorf("%q: want error", name)
		}
	}
}

// @created-by T009
func TestRegistryConfigDefault(t *testing.T) {
	r := newRegistry(t)
	if !r.Config().Enabled() {
		t.Error("default config must be enabled")
	}
	if err := r.Config().Decode(&struct{}{}); err != nil {
		t.Errorf("decode of the empty config: %v", err)
	}
}
