package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestMCPFailureRecorderMasksAndCuts records one failure with a secret and long
// texts. One row is stored, the secret is masked and the texts are cut to 100
// and 300 characters.
//
// @created-by T054
// @spec FR-052
func TestMCPFailureRecorderMasksAndCuts(t *testing.T) {
	ctx := t.Context()
	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// The fake secret is built at run time, so no token literal is in the source.
	secret := "ghp_" + strings.Repeat("A1b2", 9)
	rec := newMCPFailureRecorder(st)
	err = rec.RecordMCPFailure(ctx, apiproto.MCPFailureReport{
		Tool:  "tool_" + strings.Repeat("é", 200),
		At:    apiproto.Time{Time: time.Now().Add(-time.Minute)},
		Error: "failed with " + secret + " " + strings.Repeat("é", 400),
	})
	if err != nil {
		t.Fatalf("RecordMCPFailure: %v", err)
	}

	sum, err := st.MCPFailureSummary(ctx, time.Now())
	if err != nil {
		t.Fatalf("MCPFailureSummary: %v", err)
	}
	if sum.Count24h != 1 || sum.Last == nil {
		t.Fatalf("summary = %+v, want one stored row", sum)
	}
	if n := len([]rune(sum.Last.Tool)); n != 100 {
		t.Errorf("tool length = %d, want 100", n)
	}
	if n := len([]rune(sum.Last.Error)); n != 300 {
		t.Errorf("error length = %d, want 300", n)
	}
	if strings.Contains(sum.Last.Error, secret) {
		t.Errorf("error keeps the secret: %q", sum.Last.Error)
	}
	if !strings.Contains(sum.Last.Error, "[REDACTED:") {
		t.Errorf("error has no mask marker: %q", sum.Last.Error)
	}
}
