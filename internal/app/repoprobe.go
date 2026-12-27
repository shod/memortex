package app

import (
	"sync"
	"time"

	"github.com/shod/memortex/internal/gitrepo"
)

// repoProbeTTL is how long the probe keeps what it learned from the disk. A repository can be
// created, moved or get a new origin while the daemon runs, so the caches live for a short
// time only. The scope runner (T023) reads the origins from disk on its own every cycle.
const repoProbeTTL = time.Minute

// repoProbe is the real claudecode.RepoProbe: it finds the repository root of a path and the
// normalized origin of that repository (the user part is removed). It is safe for concurrent
// use: gitrepo.Cache is not, so a mutex guards both caches.
//
// @created-by T024
// @spec FR-001, FR-010
type repoProbe struct {
	now func() time.Time

	mu      sync.Mutex
	started time.Time
	roots   *gitrepo.Cache
	origins map[string]string // root -> normalized origin, "" when there is none
}

// newRepoProbe returns an empty probe. A nil now means time.Now.
//
// @created-by T024
func newRepoProbe(now func() time.Time) *repoProbe {
	if now == nil {
		now = time.Now
	}
	p := &repoProbe{now: now}
	p.reset()
	return p
}

// reset drops both caches. The caller holds p.mu (or owns p).
//
// @created-by T024
func (p *repoProbe) reset() {
	p.started = p.now()
	p.roots = gitrepo.NewCache()
	p.origins = make(map[string]string)
}

// Root returns the repository root that holds path and the normalized origin of that
// repository. A repository without a readable origin gives the root and an empty origin
// with ok=true. A path outside any repository gives ok=false.
//
// @created-by T024
// @spec FR-001, FR-010, FR-011
func (p *repoProbe) Root(path string) (root, origin string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.now().Sub(p.started) > repoProbeTTL {
		p.reset()
	}
	root, ok = p.roots.FindRoot(path)
	if !ok {
		return "", "", false
	}
	if cached, hit := p.origins[root]; hit {
		return root, cached, true
	}
	origin = ""
	if raw, found, err := gitrepo.Origin(root); err == nil && found {
		if norm, normOK := gitrepo.NormalizeOrigin(raw); normOK {
			origin = norm
		}
	}
	p.origins[root] = origin
	return root, origin, true
}
