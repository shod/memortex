package exthost

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
)

// ownerCore is the owner name of an item that the core registers.
const ownerCore = "core"

// RouteName is the method and the pattern of an HTTP route.
//
// @created-by T014
type RouteName struct{ Method, Pattern string }

// CoreNames lists the names that the core owns. The start checks compare the
// items of every module with these names. The app fills the struct.
//
// @created-by T014
type CoreNames struct {
	Tools         []string
	Routes        []RouteName
	Commands      []string
	Tables        []string
	BundleFolders []string
	SourceKinds   []string
	CardTypes     []string
	EventTypes    []string
}

// Host holds the registered items of the enabled modules.
//
// @created-by T014
// @modified-by T023
type Host struct {
	modules []ext.RegistryItems
	configs map[string]ext.Config

	// jobMu guards jobs.
	jobMu sync.Mutex
	// jobs are the job runners, by module and job name (T023).
	jobs map[string]*JobRunner
}

// Modules returns the items of the enabled modules, in the order of the build.
//
// @created-by T014
func (h *Host) Modules() []ext.RegistryItems {
	return append([]ext.RegistryItems(nil), h.modules...)
}

// Names returns the names of the enabled modules, in the order of the build.
//
// @created-by T016
func (h *Host) Names() []string {
	if h == nil {
		return nil
	}
	names := make([]string, 0, len(h.modules))
	for _, m := range h.modules {
		names = append(names, m.Module)
	}
	return names
}

// Build calls Register of each enabled module and runs the start checks
// (FR-018). A module with `enabled = false` is not registered. A Register
// error stops the build and names the module; an *ext.ConfigError keeps its
// type (use errors.As).
//
// @created-by T014
// @modified-by T016
// @spec FR-018
func Build(modules []ext.Module, cfg config.Config, core CoreNames) (*Host, error) {
	return buildWith(modules, func(name string) map[string]any { return moduleTable(cfg, name) }, cfg.LegacyTable, core)
}

// moduleTable returns the table [modules.<name>] of the config.
//
// @modified-by T015
func moduleTable(cfg config.Config, name string) map[string]any { return cfg.ModuleTable(name) }

// enabled reports the core key `enabled` of a module table. The default is true.
func enabled(table map[string]any) bool {
	if v, ok := table["enabled"].(bool); ok {
		return v
	}
	return true
}

func build(modules []ext.Module, table func(string) map[string]any, core CoreNames) (*Host, error) {
	return buildWith(modules, table, nil, core)
}

// buildWith is build with a reader of the old top-level config tables. The module gets such a
// table only after it declared it with Registry.LegacyConfig (@created-by T051).
func buildWith(modules []ext.Module, table, legacy func(string) map[string]any, core CoreNames) (*Host, error) {
	ck := newChecker(core)
	h := &Host{configs: map[string]ext.Config{}}
	for _, m := range modules {
		name := m.Name()
		if !enabled(table(name)) {
			continue
		}
		cfg := ext.NewConfigWithLegacy(table(name), legacy)
		reg, err := ext.NewRegistry(name, cfg)
		if err != nil {
			return nil, fmt.Errorf("module %q: %w", name, err)
		}
		if err := m.Register(reg); err != nil {
			return nil, fmt.Errorf("module %q: register: %w", name, err)
		}
		it := reg.Items()
		if err := ck.add(it); err != nil {
			return nil, err
		}
		h.modules = append(h.modules, it)
		h.configs[name] = cfg
	}
	return h, nil
}

// Item kinds of the start checks. They appear in the error text.
const (
	kindModule  = "module name"
	kindTool    = "tool"
	kindRoute   = "route"
	kindCommand = "command"
	kindTable   = "table"
	kindBundle  = "bundle folder"
	kindSource  = "source kind"
	kindCard    = "card type"
	kindEvent   = "event type"
)

type item struct{ kind, name string }

// checker keeps the owner of every item seen so far.
type checker struct {
	owners map[item]string
	// patterns are the mux patterns of every route seen so far, with their owners. The route
	// check registers them in a scratch mux, so it finds the overlaps that the mux refuses.
	patterns []routeOwner
}

// routeOwner is the mux pattern of a route and its owner.
type routeOwner struct{ pattern, owner string }

func newChecker(core CoreNames) *checker {
	c := &checker{owners: map[item]string{}}
	add := func(kind string, names []string) {
		for _, n := range names {
			c.owners[item{kind, n}] = ownerCore
		}
	}
	add(kindTool, core.Tools)
	add(kindCommand, core.Commands)
	add(kindTable, core.Tables)
	add(kindBundle, core.BundleFolders)
	add(kindSource, core.SourceKinds)
	add(kindCard, core.CardTypes)
	add(kindEvent, core.EventTypes)
	for _, r := range core.Routes {
		c.owners[item{kindRoute, routeKey(r.Method, r.Pattern)}] = ownerCore
		c.patterns = append(c.patterns, routeOwner{muxPattern(r.Method, r.Pattern), ownerCore})
	}
	// The API server registers a catch-all "/" for unknown paths and wrong methods.
	c.patterns = append(c.patterns, routeOwner{"/", ownerCore})
	return c
}

// muxPattern returns the Go mux pattern of a route.
func muxPattern(method, pattern string) string {
	if method == "" {
		return pattern
	}
	return method + " " + pattern
}

// registersInMux reports whether the Go mux accepts all the patterns together. The mux panics
// on a pattern that is not valid or that conflicts with another one; the scratch mux turns the
// panic into false.
func registersInMux(patterns ...string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	mux := http.NewServeMux()
	for _, p := range patterns {
		mux.Handle(p, http.NotFoundHandler())
	}
	return true
}

// checkRoute checks one module route against the core routes and the earlier routes with the
// mux itself, so a conflict that differs in text ("GET /cards/{x}" and "GET /cards/{id}") is
// a start error that names both owners and not a panic of the API server. A route with no
// method, and the pattern "/", are refused: the first takes the other methods of a core path,
// the second is the catch-all of the core.
func (c *checker) checkRoute(module string, r ext.Route) error {
	if r.Method == "" {
		return fmt.Errorf("module %q: route %q has no method", module, r.Pattern)
	}
	if r.Pattern == "/" || strings.TrimSpace(r.Pattern) == "" {
		return fmt.Errorf("module %q: route pattern %q is not allowed", module, r.Pattern)
	}
	p := muxPattern(r.Method, r.Pattern)
	for _, prev := range c.patterns {
		if !registersInMux(prev.pattern, p) {
			return fmt.Errorf("module %q: route %q overlaps route %q of %s", module, p, prev.pattern, prev.owner)
		}
	}
	if !registersInMux(p) {
		return fmt.Errorf("module %q: route %q is not a valid pattern", module, p)
	}
	c.patterns = append(c.patterns, routeOwner{p, fmt.Sprintf("module %q", module)})
	return nil
}

func routeKey(method, pattern string) string { return method + " " + pattern }

// itemsOf lists every checked item of a module in one flat table.
func itemsOf(it ext.RegistryItems) []item {
	out := []item{{kindModule, it.Module}}
	for _, t := range it.Tools {
		out = append(out, item{kindTool, t.Name})
	}
	for _, r := range it.Routes {
		out = append(out, item{kindRoute, routeKey(r.Method, r.Pattern)})
	}
	for _, cmd := range it.Commands {
		out = append(out, item{kindCommand, cmd.Name})
	}
	if it.Migrations != nil {
		for _, t := range it.Migrations.Tables {
			out = append(out, item{kindTable, t})
		}
	}
	for _, b := range it.BundleSections {
		out = append(out, item{kindBundle, b.Folder})
	}
	for _, d := range it.DerivedKinds {
		if d.SourceKind != "" {
			out = append(out, item{kindSource, d.SourceKind})
		}
		if d.CardType != "" {
			out = append(out, item{kindCard, d.CardType})
		}
	}
	for _, e := range it.EventTypes {
		out = append(out, item{kindEvent, e})
	}
	return out
}

// add checks the items of one module against the core and the earlier modules.
// It records the items of the module when all checks pass.
func (c *checker) add(it ext.RegistryItems) error {
	owner := fmt.Sprintf("module %q", it.Module)
	for _, i := range itemsOf(it) {
		if prev, dup := c.owners[i]; dup {
			return fmt.Errorf("module %q: %s %q is already registered by %s", it.Module, i.kind, i.name, prev)
		}
		c.owners[i] = owner
	}
	for _, r := range it.Routes {
		if err := c.checkRoute(it.Module, r); err != nil {
			return err
		}
	}
	return nil
}
