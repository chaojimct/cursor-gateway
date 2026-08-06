package config

import "testing"

func TestDefaultRemoteGateway(t *testing.T) {
	cfg := Default()
	if cfg.Cursor.Force {
		t.Fatal("force should be false by default")
	}
	if cfg.Cursor.UseDaemon {
		t.Fatal("use_daemon is deprecated in ACP v2 and should default false")
	}
	if !cfg.Session.Enabled {
		t.Fatal("session should be enabled by default")
	}
	if !cfg.Cursor.IsModelProfile() {
		t.Fatal("gateway always runs in remote API mode")
	}
}
