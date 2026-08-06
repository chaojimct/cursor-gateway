package workspace

import (
	"os"
	"path/filepath"

	"github.com/chaojimct/cli-agent-gateway/internal/config"
)

// Effective returns the gateway sandbox — never a client project path on gateway disk.
func Effective(cfg *config.CursorConfig, _ string) string {
	return EnsureModelSandbox(cfg)
}

// ForSession is the ACP session cwd: always the isolated gateway sandbox.
func ForSession(cfg *config.CursorConfig, _ string, _ bool) string {
	return ResolveModelSandbox(cfg)
}

// ResolveModelSandbox returns the absolute isolated sandbox path.
func ResolveModelSandbox(cfg *config.CursorConfig) string {
	ws := EnsureModelSandbox(cfg)
	if abs, err := filepath.Abs(ws); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(ws)
}

// Resolve returns the absolute sandbox path (legacy alias).
func Resolve(cfg *config.CursorConfig, _ string) string {
	return ResolveModelSandbox(cfg)
}

// EnsureModelSandbox creates and returns the isolated sandbox path on the gateway host.
func EnsureModelSandbox(cfg *config.CursorConfig) string {
	if cfg != nil && cfg.ModelWorkspace != "" {
		_ = os.MkdirAll(cfg.ModelWorkspace, 0700)
		return cfg.ModelWorkspace
	}
	home, err := os.UserHomeDir()
	if err != nil {
		dir := filepath.Join(os.TempDir(), "cli-agent-gateway-sandbox")
		_ = os.MkdirAll(dir, 0700)
		return dir
	}
	dir := filepath.Join(home, ".cli-agent-gateway", "sandbox")
	_ = os.MkdirAll(dir, 0700)
	return dir
}
