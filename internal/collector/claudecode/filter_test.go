package claudecode

import "testing"

const filterCwd = `C:\Projects\demo`

// testFilterConfig returns the default thresholds (cc.min_user_turns = 2,
// cc.min_chars = 500) and the LLM work folder of the daemon.
func testFilterConfig() filterConfig {
	return filterConfig{
		MinUserTurns: 2,
		MinChars:     500,
		LLMWorkDir:   `C:\Users\me\AppData\shod\llm-workdir`,
	}
}

// longSession is a session that is big enough to pass the too_short filter.
func longSession() sessionInfo {
	return sessionInfo{UserTurns: 5, Chars: 5000}
}

// segmentOf builds a segment from a built test session.
func segmentOf(t *testing.T, b *sessionBuilder) segment {
	t.Helper()
	return segment{Kind: kindDialog, Events: eventsOf(t, b)}
}

func TestSkipReasonTooShort(t *testing.T) {
	seg := segmentOf(t, newTestSession().userText("hi").assistantText("hello"))
	tests := []struct {
		name string
		sess sessionInfo
		want string
	}{
		{"few turns and few chars", sessionInfo{UserTurns: 1, Chars: 100}, skipTooShort},
		{"zero turns and zero chars", sessionInfo{}, skipTooShort},
		{"chars just below the limit", sessionInfo{UserTurns: 1, Chars: 499}, skipTooShort},
		{"enough turns", sessionInfo{UserTurns: 2, Chars: 100}, ""},
		{"enough chars", sessionInfo{UserTurns: 1, Chars: 500}, ""},
		{"enough turns and chars", longSession(), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := skipReason(seg, tt.sess, testFilterConfig()); got != tt.want {
				t.Fatalf("skipReason = %q, want %q", got, tt.want)
			}
		})
	}
}

// The thresholds come from the settings, not from constants.
func TestSkipReasonUsesConfigThresholds(t *testing.T) {
	seg := segmentOf(t, newTestSession().userText("hi").assistantText("hello"))
	sess := sessionInfo{UserTurns: 3, Chars: 800}
	cfg := testFilterConfig()
	cfg.MinUserTurns = 4
	cfg.MinChars = 1000
	if got := skipReason(seg, sess, cfg); got != skipTooShort {
		t.Fatalf("with strict thresholds: skipReason = %q, want %q", got, skipTooShort)
	}
	cfg.MinUserTurns = 3
	if got := skipReason(seg, sess, cfg); got != "" {
		t.Fatalf("with 3 turns allowed: skipReason = %q, want empty", got)
	}
}

func TestSkipReasonCommandsOnly(t *testing.T) {
	tests := []struct {
		name  string
		build func(b *sessionBuilder)
		want  string
	}{
		{
			name:  "one slash command",
			build: func(b *sessionBuilder) { b.slashCommand("clear") },
			want:  skipCommandsOnly,
		},
		{
			name: "slash commands and their output",
			build: func(b *sessionBuilder) {
				b.slashCommand("compact").slashOutput("Compacted").slashCommand("clear")
			},
			want: skipCommandsOnly,
		},
		{
			name: "slash command and a real message",
			build: func(b *sessionBuilder) {
				b.slashCommand("init").userText("please check the build")
			},
			want: "",
		},
		{
			name: "slash command and assistant text",
			build: func(b *sessionBuilder) {
				b.slashCommand("init").assistantText("done")
			},
			want: "",
		},
		{
			name:  "plain dialog",
			build: func(b *sessionBuilder) { b.userText("hi").assistantText("hello") },
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestSession()
			tt.build(b)
			if got := skipReason(segmentOf(t, b), longSession(), testFilterConfig()); got != tt.want {
				t.Fatalf("skipReason = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSkipReasonExcluded(t *testing.T) {
	seg := segmentOf(t, newTestSession().userText("hi").assistantText("hello"))
	tests := []struct {
		name    string
		cwd     string
		exclude []string
		want    string
	}{
		{"cwd is in the list", `C:\Projects\secret`, []string{`C:\Projects\secret`}, skipExcluded},
		{"cwd is under a listed folder", `C:\Projects\secret\sub\dir`, []string{`C:\Projects\secret`}, skipExcluded},
		{"case and slashes differ", `c:/projects/SECRET/x`, []string{`C:\Projects\Secret`}, skipExcluded},
		{"sibling with the same prefix", `C:\Projects\secret2`, []string{`C:\Projects\secret`}, ""},
		{"other folder", `C:\Projects\demo`, []string{`C:\Projects\secret`}, ""},
		{"empty list", `C:\Projects\demo`, nil, ""},
		{"empty cwd", "", []string{`C:\Projects\secret`}, ""},
		{"second entry matches", `D:\work\x`, []string{`C:\Projects\secret`, `D:\work`}, skipExcluded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testFilterConfig()
			cfg.ExcludeCwd = tt.exclude
			sess := longSession()
			sess.Excluded = isExcludedCwd(tt.cwd, cfg)
			if got := skipReason(seg, sess, cfg); got != tt.want {
				t.Fatalf("skipReason = %q, want %q", got, tt.want)
			}
		})
	}
}

// The LLM work folder is excluded even when it is not in exclude_cwd.
func TestSkipReasonLLMWorkDirAlwaysExcluded(t *testing.T) {
	seg := segmentOf(t, newTestSession().userText("hi").assistantText("hello"))
	cfg := testFilterConfig()
	for _, cwd := range []string{cfg.LLMWorkDir, cfg.LLMWorkDir + `\run-1`} {
		sess := longSession()
		sess.Excluded = isExcludedCwd(cwd, cfg)
		if got := skipReason(seg, sess, cfg); got != skipExcluded {
			t.Fatalf("cwd %q: skipReason = %q, want %q", cwd, got, skipExcluded)
		}
	}
}

func TestSkipReasonPriority(t *testing.T) {
	cfg := testFilterConfig()
	cfg.ExcludeCwd = []string{`C:\Projects\secret`}
	short := sessionInfo{Excluded: isExcludedCwd(`C:\Projects\secret`, cfg), UserTurns: 1, Chars: 10}
	commands := segmentOf(t, newTestSession().slashCommand("clear"))
	plain := segmentOf(t, newTestSession().userText("hi").assistantText("hello"))

	if got := skipReason(commands, short, cfg); got != skipExcluded {
		t.Errorf("excluded + too_short + commands_only: got %q, want %q", got, skipExcluded)
	}
	short.Excluded = isExcludedCwd(filterCwd, cfg)
	if got := skipReason(commands, short, cfg); got != skipTooShort {
		t.Errorf("too_short + commands_only: got %q, want %q", got, skipTooShort)
	}
	if got := skipReason(commands, longSession(), cfg); got != skipCommandsOnly {
		t.Errorf("commands_only alone: got %q, want %q", got, skipCommandsOnly)
	}
	if got := skipReason(plain, longSession(), cfg); got != "" {
		t.Errorf("no reason: got %q, want empty", got)
	}
}
