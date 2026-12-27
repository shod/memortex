package example

import "github.com/shod/memortex/ext"

// DaemonOf returns the daemon view that the module stored in OnStart. It is nil before the
// daemon starts. Only tests use it.
//
// @created-by T027
func DaemonOf(m ext.Module) ext.Daemon {
	ref := m.(*module).daemon.Load()
	if ref == nil {
		return nil
	}
	return ref.d
}

// ScopeCalls returns the number of runs of the scope hook of the module. Only tests use it.
//
// @created-by T028
func ScopeCalls(m ext.Module) int64 { return m.(*module).scopeCalls.Load() }

// FailScope makes the scope hook of the module return an error (or stops that). Only tests use it.
//
// @created-by T028
func FailScope(m ext.Module, fail bool) { m.(*module).failScope.Store(fail) }

// BundleLoads returns the loads that the core passed to the bundle section of the module, in
// order. Only tests use it.
//
// @created-by T031
func BundleLoads(m ext.Module) []ext.BundleLoad { return m.(*module).bundle.snapshot() }
