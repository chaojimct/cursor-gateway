package workspace

import (
	"path/filepath"
	"testing"

	"github.com/chaojimct/cli-agent-gateway/internal/config"
)

func TestForSessionAlwaysSandbox(t *testing.T) {
	cfg := config.Default()
	sandbox := EnsureModelSandbox(&cfg.Cursor)

	got := ForSession(&cfg.Cursor, "/any/client/path", false)
	want, _ := filepath.Abs(sandbox)
	want = filepath.Clean(want)
	got = filepath.Clean(got)
	if got != want {
		t.Fatalf("got %q want sandbox %q", got, want)
	}
}

func TestForSessionClientToolsStillSandbox(t *testing.T) {
	cfg := config.Default()
	cfg.Cursor.Workspace = "/gateway/project"
	got := ForSession(&cfg.Cursor, "/client/project", true)
	sandbox := EnsureModelSandbox(&cfg.Cursor)
	want, _ := filepath.Abs(sandbox)
	if got != filepath.Clean(want) {
		t.Fatalf("client tools must not use gateway workspace, got %q want %q", got, want)
	}
}
