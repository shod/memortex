package app

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// providerSettingKey is the setting that selects the LLM provider.
//
// @created-by T002
const providerSettingKey = "llm.provider"

// providerMarkerKey is the setting that holds the value of the config key
// [llm] provider that the daemon applied last. It is empty after a start without
// the key. It is not a user setting.
//
// @created-by T002
const providerMarkerKey = "llm.provider_from_config"

// configProviderPending reports whether the next daemon start writes the
// provider of the config file: the key is set, and the marker does not hold it
// or the stored provider is missing or not allowed. cfgProvider is "" when the
// key is not set.
//
// @created-by T002
func configProviderPending(cfgProvider, stored, marker string, markerSet bool) bool {
	if cfgProvider == "" {
		return false
	}
	// The carder trims the stored value before it checks it.
	return !markerSet || marker != cfgProvider || !config.ValidLLMProvider(strings.TrimSpace(stored))
}

// applyConfigProvider writes a pending value of the config key [llm] provider
// to the provider setting and to the marker, in one transaction. In all other
// cases with a set key it writes nothing, so a later choice of the user stays in
// force. Without the key it only clears the marker, so a key that the user adds
// again is applied again.
//
// @created-by T002
func applyConfigProvider(ctx context.Context, st *store.Store, cfgProvider string, logger *slog.Logger) error {
	marker, markerSet, err := st.GetSetting(ctx, providerMarkerKey)
	if err != nil {
		return fmt.Errorf("apply [llm] provider from the config: %w", err)
	}
	if cfgProvider == "" {
		if marker == "" {
			return nil
		}
		if err := st.SetSetting(ctx, providerMarkerKey, ""); err != nil {
			return fmt.Errorf("clear the marker of [llm] provider: %w", err)
		}

		return nil
	}
	stored, _, err := st.GetSetting(ctx, providerSettingKey)
	if err != nil {
		return fmt.Errorf("apply [llm] provider from the config: %w", err)
	}
	if !configProviderPending(cfgProvider, stored, marker, markerSet) {
		return nil
	}
	if err := st.SetSettings(ctx, map[string]string{
		providerSettingKey: cfgProvider,
		providerMarkerKey:  cfgProvider,
	}); err != nil {
		return fmt.Errorf("apply [llm] provider from the config: %w", err)
	}
	logger.Info("llm provider set from the config", "key", providerSettingKey, "provider", cfgProvider)

	return nil
}
