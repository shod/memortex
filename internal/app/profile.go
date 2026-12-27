package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/profile"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// Profile source row (contracts/profile-file.md, "Sync").
const (
	profileKind          = "manual"
	profileName          = "profile"
	profileIntervalS     = 900
	profilePathSetting   = "profile.path"
	profileSourceConfig  = "{}"
	profileSourceEnabled = true
)

// ensureProfileSource creates the profile source row (kind manual, name
// profile) when no source of that name exists. An existing row stays unchanged,
// so the row is created only once.
//
// @created-by T021
// @spec FR-062
func ensureProfileSource(ctx context.Context, st *store.Store) error {
	srcs, err := st.ListSources(ctx)
	if err != nil {
		return fmt.Errorf("ensure profile source: %w", err)
	}
	for _, s := range srcs {
		if s.Kind == profileKind && s.Name == profileName {
			return nil
		}
	}
	_, err = st.UpsertSource(ctx, store.Source{
		Kind:          profileKind,
		Name:          profileName,
		Enabled:       profileSourceEnabled,
		SyncIntervalS: profileIntervalS,
		ConfigJSON:    profileSourceConfig,
	})
	if err != nil {
		return fmt.Errorf("ensure profile source: %w", err)
	}
	return nil
}

// profileFactory is the scheduler factory of the manual kind. The path is
// resolved on each sync from the profile.path setting, so a changed setting
// applies without a restart. Other manual sources are not synced here.
//
// @created-by T021
// @spec FR-062
func profileFactory(st *store.Store, cfg config.Config, logger *slog.Logger) scheduler.Factory {
	return func(src store.Source) (scheduler.Job, error) {
		if src.Name != profileName {
			return nil, &scheduler.JobError{Kind: "config", SafeMsg: "unknown manual source"}
		}
		c, err := profile.New(profile.Options{
			Store: st,
			Path: func(ctx context.Context) string {
				setting, _, err := st.GetSetting(ctx, profilePathSetting)
				if err != nil {
					logger.Warn("profile path setting not read; default path used", "error", err.Error())
					setting = ""
				}
				return config.ResolveProfilePath(setting, cfg.ConfigPath)
			},
			Logger: logger,
		})
		if err != nil {
			return nil, &scheduler.JobError{Kind: "config", SafeMsg: "cannot build profile collector", Err: err}
		}
		return profileJob{c: c, src: src}, nil
	}
}

// profileSyncer is the part of the profile Collector the job uses.
type profileSyncer interface {
	Sync(ctx context.Context, source store.Source) (store.SyncRun, error)
}

// profileJob adapts the profile Collector to scheduler.Job.
//
// @created-by T021
type profileJob struct {
	c   profileSyncer
	src store.Source
}

// Run syncs the profile file and copies the counters.
//
// @created-by T021
func (j profileJob) Run(ctx context.Context, _ scheduler.Trigger) (scheduler.Result, error) {
	r, err := j.c.Sync(ctx, j.src)
	res := scheduler.Result{
		ItemsSeen:    r.ItemsSeen,
		ItemsNew:     r.ItemsNew,
		ItemsUpdated: r.ItemsUpdated,
		CardsCreated: r.CardsCreated,
	}
	if err != nil {
		return res, &scheduler.JobError{Kind: "io", SafeMsg: "profile sync failed", Err: err}
	}
	return res, nil
}
