package tray

import (
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T014
// @spec FR-008

// US1 scenario 5: a sync answer with off sources shows one message with the
// names; the names are cleaned like other daemon text.
func TestActionSyncOffMessage(t *testing.T) {
	cases := []struct {
		name string
		off  []string
		want string
	}{
		{"one source", []string{"codex"}, "Not synced, off in the config: codex."},
		{"two sources", []string{"claude-code", "codex"}, "Not synced, off in the config: claude-code, codex."},
		{"white space in a name", []string{" my\r\n\tcodex "}, "Not synced, off in the config: my codex."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := connectedDaemon(t, "")
			d.syncAns = apiproto.SyncAnswer{Started: []string{"notes"}, Off: tc.off}
			r := startActions(t, d, "", true)

			r.sh.Click(MenuSync)

			r.waitMessages(t, 1)
			settleClicks()
			msgs := r.sh.Messages()
			if len(msgs) != 1 || msgs[0] != tc.want {
				t.Errorf("messages = %q, want one %q", msgs, tc.want)
			}
			noToken(t, d, msgs)
		})
	}
}

// FR-008: an answer with no off source shows no message.
func TestActionSyncNoOffNoMessage(t *testing.T) {
	d := connectedDaemon(t, "")
	d.syncAns = apiproto.SyncAnswer{Started: []string{"codex"}, Off: []string{}}
	r := startActions(t, d, "", true)

	r.sh.Click(MenuSync)

	waitCall(t, d, "Sync:")
	settleClicks()
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("messages = %q, want none", m)
	}
}
