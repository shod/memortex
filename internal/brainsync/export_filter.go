package brainsync

import "github.com/shod/memortex/internal/store"

// ExportFilter limits what an export writes (FR-001, FR-002).
//
// @created-by T001
// @spec FR-001, FR-002
type ExportFilter struct {
	// Project slugs that the export may write. Empty: no limit.
	//
	// @created-by T001
	// @spec FR-001
	Projects []string

	// Source names whose cards the export never writes, for example
	// "markdown:private-specs". Exact match. The limit applies also when
	// Projects is empty.
	//
	// @created-by T002
	// @spec FR-003, FR-004
	ExcludeSources []string
}

// apply returns the snapshot that the export may write and the set of uids of
// the dropped cards (research R4).
//
// An empty Projects list and an empty ExcludeSources list return the snapshot
// unchanged and an empty set. A card whose source name is in ExcludeSources is
// dropped, whatever its project. With a Projects list, a card stays only when its
// project slug is listed (exact match); a card without a project is dropped. A
// project stays when it has a kept card. An entity stays when a kept card links
// it. A link whose other card is a dropped card is removed.
// apply copies the slices it changes and never modifies snap.
//
// @created-by T001
// @modified-by T011, T002
// @spec FR-001, FR-002
func (f ExportFilter) apply(snap store.ExportSnapshot) (store.ExportSnapshot, map[string]bool) {
	dropped := map[string]bool{}
	if len(f.Projects) == 0 && len(f.ExcludeSources) == 0 {
		return snap, dropped
	}

	listed := make(map[string]bool, len(f.Projects))
	for _, slug := range f.Projects {
		listed[slug] = true
	}
	excluded := make(map[string]bool, len(f.ExcludeSources))
	for _, name := range f.ExcludeSources {
		excluded[name] = true
	}
	allowedIDs := make(map[int64]bool, len(snap.Projects))
	for _, p := range snap.Projects {
		if listed[p.Slug] {
			allowedIDs[p.ID] = true
		}
	}

	keptCards := make([]store.ExportCard, 0, len(snap.Cards))
	for _, c := range snap.Cards {
		inProjects := len(f.Projects) == 0 || (c.ProjectID != nil && allowedIDs[*c.ProjectID])
		if inProjects && !excluded[c.Source.SourceName] {
			keptCards = append(keptCards, c)
			continue
		}
		dropped[c.Card.UID] = true
	}

	usedProjects := map[int64]bool{}
	usedEntities := map[int64]bool{}
	for i, c := range keptCards {
		if c.ProjectID != nil {
			usedProjects[*c.ProjectID] = true
		}
		for _, id := range c.EntityIDs {
			usedEntities[id] = true
		}
		links := make([]store.ExportLink, 0, len(c.Links))
		for _, l := range c.Links {
			if !dropped[l.OtherUID] {
				links = append(links, l)
			}
		}
		keptCards[i].Links = links
	}

	out := store.ExportSnapshot{
		Cards:    keptCards,
		Entities: make([]store.Entity, 0, len(usedEntities)),
		Projects: make([]store.ExportProject, 0, len(usedProjects)),
	}
	for _, e := range snap.Entities {
		if usedEntities[e.ID] {
			out.Entities = append(out.Entities, e)
		}
	}
	for _, p := range snap.Projects {
		if usedProjects[p.ID] {
			out.Projects = append(out.Projects, p)
		}
	}
	return out, dropped
}
