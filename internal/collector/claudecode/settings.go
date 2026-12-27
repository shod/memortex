package claudecode

import (
	"context"

	"github.com/shod/memortex/internal/store"
)

// Settings are the cc.* settings (and llm.max_card_chars) that one Sync reads.
//
// @created-by T049
// @spec FR-022
type Settings struct {
	IdleMinutes     int
	MinUserTurns    int
	MinChars        int
	RunMinToolCalls int
	RunMinMinutes   int
	MaxCardChars    int
}

// ReadSettings reads the collector settings from st. loadRun uses it, so the
// settings drift test (research R10) checks the same readers a Sync uses.
//
// @created-by T049
// @spec FR-022
func ReadSettings(ctx context.Context, st *store.Store) Settings {
	def := defaultDigestConfig()

	return Settings{
		IdleMinutes:     st.SettingInt(ctx, settingIdleMinutes, defaultIdleMinutes, 1, maxIdleMinutes),
		MinUserTurns:    st.SettingInt(ctx, settingMinUserTurns, defaultMinUserTurns, 0, maxMinUserTurns),
		MinChars:        st.SettingInt(ctx, settingMinChars, defaultMinChars, 0, maxMinChars),
		RunMinToolCalls: st.SettingInt(ctx, settingRunToolCalls, def.RunMinToolCalls, 1, maxRunToolCalls),
		RunMinMinutes:   st.SettingInt(ctx, settingRunMinutes, def.RunMinMinutes, 1, maxRunMinutes),
		MaxCardChars:    st.SettingInt(ctx, settingMaxCardChars, def.MaxChars, minCardChars, maxCardChars),
	}
}
