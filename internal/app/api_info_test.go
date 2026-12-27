package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// infoSource builds a statusSource over a seeded store. The config file exists
// when withFile is true.
//
// @created-by T011
func infoSource(t *testing.T, withFile bool) statusSource {
	t.Helper()
	cfg := statusConfig(t)
	cfg.APIPort = 47821
	cfg.InstanceName = "cloudpc"
	seedStatusStore(t, cfg)
	if withFile {
		if err := os.WriteFile(cfg.ConfigPath, []byte("# empty\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}
}

// TestAPIStatusInfoFields checks that GET /status carries the locations and
// the main settings in the info object.
//
// @created-by T011
// @spec FR-011
func TestAPIStatusInfoFields(t *testing.T) {
	src := infoSource(t, true)
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Info == nil {
		t.Fatal("Info is nil, want the info object")
	}
	cfg := src.cfg
	if st.Info.ConfigPath != cfg.ConfigPath {
		t.Errorf("ConfigPath = %q, want %q", st.Info.ConfigPath, cfg.ConfigPath)
	}
	if st.Info.DataDir != cfg.DataDir {
		t.Errorf("DataDir = %q, want %q", st.Info.DataDir, cfg.DataDir)
	}
	if want := config.LogPath(cfg.DataDir); st.Info.LogPath != want {
		t.Errorf("LogPath = %q, want %q", st.Info.LogPath, want)
	}
	if want := config.TokenPath(cfg.ConfigPath); st.Info.TokenPath != want {
		t.Errorf("TokenPath = %q, want %q", st.Info.TokenPath, want)
	}
	if st.Info.APIPort != 47821 {
		t.Errorf("APIPort = %d, want 47821", st.Info.APIPort)
	}
	if st.Info.InstanceName != "cloudpc" {
		t.Errorf("InstanceName = %q, want cloudpc", st.Info.InstanceName)
	}
}

// TestAPIStatusInfoConfigExists checks that config_exists is computed at each
// request: the file may disappear while the source lives.
//
// @created-by T011
// @spec FR-011
func TestAPIStatusInfoConfigExists(t *testing.T) {
	src := infoSource(t, true)
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Info == nil || !st.Info.ConfigExists {
		t.Fatalf("with the file: Info = %+v, want ConfigExists true", st.Info)
	}
	if err := os.Remove(src.cfg.ConfigPath); err != nil {
		t.Fatal(err)
	}
	st, err = src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Info == nil || st.Info.ConfigExists {
		t.Errorf("after remove: Info = %+v, want ConfigExists false", st.Info)
	}
}

// TestAPIStatusInfoSyncDir checks that sync_dir is empty with the exchange off
// and set with it on.
//
// @created-by T011
// @spec FR-011
func TestAPIStatusInfoSyncDir(t *testing.T) {
	src := infoSource(t, true)
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Info == nil || st.Info.SyncDir != "" {
		t.Fatalf("exchange off: Info = %+v, want empty SyncDir", st.Info)
	}
	src.cfg.SyncDir = t.TempDir()
	st, err = src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Info == nil || st.Info.SyncDir != src.cfg.SyncDir {
		t.Errorf("exchange on: Info = %+v, want SyncDir %q", st.Info, src.cfg.SyncDir)
	}
}

// TestAPIStatusInfoNoToken checks that the JSON of the status never holds the
// token value.
//
// @created-by T011
// @spec FR-015
func TestAPIStatusInfoNoToken(t *testing.T) {
	src := infoSource(t, true)
	const token = "secret-token-value-0123456789abcdef"
	if err := os.WriteFile(config.TokenPath(src.cfg.ConfigPath), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Info == nil {
		t.Fatal("Info is nil, want the info object")
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), token) {
		t.Errorf("status JSON holds the token value: %s", raw)
	}
}
