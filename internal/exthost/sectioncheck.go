package exthost

import (
	"context"
	"errors"
	"fmt"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/pkg/redact"
)

// errDryRun is the error of a write or a read on the daemon of a dry run.
var errDryRun = errors.New("the bundle check is a dry run: the daemon is not running")

// SectionProblem is one problem of a bundle section found by a dry run.
//
// @created-by T032
type SectionProblem struct {
	// Module is the module that registered the section.
	Module string
	// Folder is the section folder.
	Folder string
	// File is the bundle-relative path (masked), with slashes.
	File    string
	Line    int
	Column  int
	Message string
	// Warning is false for an error-level problem.
	Warning bool
}

// SectionCheck is the result of a dry run of all bundle sections.
//
// @created-by T032
type SectionCheck struct {
	// Folders are the section folders of the enabled modules, in module order.
	Folders []string
	// Problems are the problems of the sections: the limit problems of the core and a failed Load.
	Problems []SectionProblem
}

// CheckSections runs the Load function of each bundle section of the enabled modules once, with
// a daemon that refuses writes and reads and has no store. It reads the bundle like the section
// runner does and writes nothing. A Load error or panic is an error-level problem with a fixed
// message (the error text is shown only when it is a ext.SafeError). An empty bundlePath gives
// no problems.
//
// @created-by T032
// @spec FR-019
func (h *Host) CheckSections(ctx context.Context, bundlePath string) SectionCheck {
	var out SectionCheck
	if h == nil {
		return out
	}
	secrets := redact.Secrets()
	for _, it := range h.modules {
		base, _ := h.Daemon(it.Module, DaemonDeps{})
		d := dryDaemon{Daemon: base}
		for _, s := range it.BundleSections {
			out.Folders = append(out.Folders, s.Folder)
			if bundlePath == "" || s.Load == nil {
				continue
			}
			files, problems := bundle.ReadSection(bundlePath, s.Folder)
			in := ext.BundleLoad{
				Files:    make([]ext.BundleFile, 0, len(files)),
				Problems: make([]ext.BundleProblem, 0, len(problems)),
			}
			for _, f := range files {
				in.Files = append(in.Files, ext.BundleFile{Layer: string(f.Layer), Order: f.Order, Path: f.Path, Data: f.Data})
			}
			for _, p := range problems {
				file := secrets.Redact(p.File).Text
				in.Problems = append(in.Problems, ext.BundleProblem{
					Layer: string(bundle.LayerOfPath(p.File)), Path: file, Message: p.Message,
				})
				out.Problems = append(out.Problems, SectionProblem{
					Module: it.Module, Folder: s.Folder, File: file,
					Line: p.Line, Column: p.Column, Message: p.Message, Warning: p.Warning,
				})
			}
			if msg := dryLoad(ctx, s, d, in); msg != "" {
				out.Problems = append(out.Problems, SectionProblem{
					Module: it.Module, Folder: s.Folder, File: s.Folder, Line: 1, Column: 1, Message: msg,
				})
			}
		}
	}
	return out
}

// dryLoad calls Load and returns the problem message of a failure, or "" when Load succeeded.
func dryLoad(ctx context.Context, s ext.BundleSection, d ext.Daemon, in ext.BundleLoad) (msg string) {
	defer func() {
		if rec := recover(); rec != nil {
			msg = "section load panicked"
		}
	}()
	err := s.Load(ctx, d, in)
	if err == nil {
		return ""
	}
	if text, safe := ext.SafeText(err); safe {
		return fmt.Sprintf("section load failed: %s", text)
	}
	return "section load failed"
}

// dryDaemon is the daemon of a dry run. It has no store: a write, a read and a card or scope
// query fail, and an event or a wake is dropped.
type dryDaemon struct {
	ext.Daemon
}

func (dryDaemon) Write(context.Context, func(tx ext.Tx) error) error { return errDryRun }

func (dryDaemon) Read(context.Context, func(q ext.Queryer) error) error { return errDryRun }

func (dryDaemon) Cards() ext.CardReader { return dryCards{} }

func (dryDaemon) Scope() ext.ScopeReader { return dryScope{} }

func (dryDaemon) Publish(string, any) {}

func (dryDaemon) Wake(string) {}

// dryCards is the card reader of a dry run.
type dryCards struct{}

func (dryCards) Page(context.Context, ext.CardPageQuery) ([]ext.Card, error) { return nil, errDryRun }

func (dryCards) ByIDs(context.Context, []int64) ([]ext.Card, error) { return nil, errDryRun }

// dryScope is the scope reader of a dry run.
type dryScope struct{}

func (dryScope) State(context.Context) (ext.ScopeState, error) { return ext.ScopeState{}, errDryRun }

func (dryScope) OfCards(context.Context, []int64) (map[int64]string, error) { return nil, errDryRun }
