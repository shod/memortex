package gitrepo

import "path/filepath"

// Cache remembers the result of FindRoot for each folder, so repeated lookups
// during one sync do not walk the disk again. A missing repository is cached
// too. Cache is not safe for concurrent use: use one Cache per goroutine.
//
// @created-by T008
// @spec FR-010
type Cache struct {
	roots map[string]cacheEntry
}

type cacheEntry struct {
	root string
	ok   bool
}

// NewCache returns an empty Cache.
//
// @created-by T008
func NewCache() *Cache {
	return &Cache{roots: make(map[string]cacheEntry)}
}

// FindRoot returns the repository root for path, like the package function
// FindRoot, and keeps the answer for the next call with the same folder.
//
// @created-by T008
func (c *Cache) FindRoot(path string) (root string, ok bool) {
	key := filepath.Clean(path)
	if e, hit := c.roots[key]; hit {
		return e.root, e.ok
	}
	root, ok = FindRoot(path)
	c.roots[key] = cacheEntry{root: root, ok: ok}
	return root, ok
}
