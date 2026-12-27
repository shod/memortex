package example

import (
	"context"
	"slices"
	"sync"

	"github.com/shod/memortex/ext"
)

// bundleFolder is the bundle folder that the module reads.
const bundleFolder = "examples"

// bundleLog keeps the loads that the core passed to the bundle section. The example only records
// them: the core does not parse the files of a section, and a real module would parse and store
// them here.
//
// @created-by T031
type bundleLog struct {
	mu    sync.Mutex
	loads []ext.BundleLoad
}

// onBundleLoad records one load. It copies the lists, so a later change by the core cannot
// reach the record.
//
// @created-by T031
func (l *bundleLog) onBundleLoad(_ context.Context, _ ext.Daemon, in ext.BundleLoad) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.loads = append(l.loads, ext.BundleLoad{
		Files:    slices.Clone(in.Files),
		Problems: slices.Clone(in.Problems),
	})
	return nil
}

// snapshot returns a copy of the recorded loads.
//
// @created-by T031
func (l *bundleLog) snapshot() []ext.BundleLoad {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.loads)
}
