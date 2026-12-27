package exthost

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
)

// scopeHookHost builds a host with the given OnScopeApply hooks, one module per hook.
func scopeHookHost(hooks ...func(context.Context, ext.Tx, ext.ScopeChange) error) *Host {
	h := &Host{configs: map[string]ext.Config{}}
	for i, fn := range hooks {
		h.modules = append(h.modules, ext.RegistryItems{
			Module: "mod" + string(rune('a'+i)), OnScopeApply: []func(context.Context, ext.Tx, ext.ScopeChange) error{fn},
		})
	}
	return h
}

// TestScopeHookNilWithoutHooks checks that a host with no OnScopeApply hook gives no hook.
//
// @created-by T028
func TestScopeHookNilWithoutHooks(t *testing.T) {
	var nilHost *Host
	if nilHost.ScopeHook(DaemonDeps{}) != nil {
		t.Fatal("a nil host gave a hook")
	}
	if scopeHookHost().ScopeHook(DaemonDeps{}) != nil {
		t.Fatal("a host without hooks gave a hook")
	}
}

// TestScopeHookCallsModulesAndStopsOnError checks that the hook passes the item ids, calls the
// modules in order, and returns the first error without calling the next module.
//
// @created-by T028
// @spec FR-026b
func TestScopeHookCallsModulesAndStopsOnError(t *testing.T) {
	var ids []int64
	boom := errors.New("boom")
	called := ""
	h := scopeHookHost(
		func(_ context.Context, _ ext.Tx, c ext.ScopeChange) error {
			ids = c.ItemIDs
			called += "a"
			return nil
		},
		func(context.Context, ext.Tx, ext.ScopeChange) error { called += "b"; return boom },
		func(context.Context, ext.Tx, ext.ScopeChange) error { called += "c"; return nil },
	)
	hook := h.ScopeHook(DaemonDeps{})
	if hook == nil {
		t.Fatal("no hook")
	}
	err := hook(t.Context(), (*sql.Tx)(nil), []int64{7, 8})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want boom", err)
	}
	if called != "ab" || !slices.Equal(ids, []int64{7, 8}) {
		t.Errorf("called %q, ids %v, want ab and [7 8]", called, ids)
	}
}

// TestScopeHookPanicIsAnError checks that a panic becomes an error, gives one fixed log line with
// the module name, and does not log the panic value.
//
// @created-by T028
// @spec FR-026b
func TestScopeHookPanicIsAnError(t *testing.T) {
	h := scopeHookHost(func(context.Context, ext.Tx, ext.ScopeChange) error { panic("secret-panic-value") })
	var lg jobLog
	hook := h.ScopeHook(DaemonDeps{Logger: slog.New(slog.NewTextHandler(&lg, nil))})
	if err := hook(t.Context(), (*sql.Tx)(nil), nil); err == nil || strings.Contains(err.Error(), "secret-panic-value") {
		t.Fatalf("error = %v, want an error without the panic value", err)
	}
	out := lg.String()
	if strings.Count(out, "module hook panicked") != 1 || !strings.Contains(out, "moda") {
		t.Fatalf("log = %q, want one panic line with the module name", out)
	}
	if strings.Contains(out, "secret-panic-value") {
		t.Fatalf("log holds the panic value: %q", out)
	}
}
