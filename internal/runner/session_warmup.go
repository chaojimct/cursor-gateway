package runner

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chaojimct/cli-agent-gateway/internal/acp"
	"github.com/chaojimct/cli-agent-gateway/internal/acpsession"
	"github.com/chaojimct/cli-agent-gateway/internal/config"
	wsutil "github.com/chaojimct/cli-agent-gateway/internal/workspace"
)

type warmSession struct {
	sessionID  string
	workspace  string
	model      string
	mode       string
	configured bool
	newResult  acp.SessionNewResult
}

func (w warmSession) acpSession() *acpsession.Session {
	if w.sessionID == "" {
		return nil
	}
	s := &acpsession.Session{SessionID: w.sessionID, NewResult: w.newResult}
	s.Catalog = acpsession.BuildModelCatalog(&w.newResult)
	return s
}

// sessionWarmup keeps pre-created ACP sessions ready for fast first-turn latency.
type sessionWarmup struct {
	mu     sync.Mutex
	ready  []warmSession
	target int
	cfg    *config.CursorConfig
	logger *slog.Logger
	busy   atomic.Bool
}

func newSessionWarmup(cfg *config.CursorConfig, logger *slog.Logger) *sessionWarmup {
	target := 0
	if cfg != nil {
		target = cfg.SessionWarmup
	}
	if target <= 0 {
		return nil
	}
	return &sessionWarmup{target: target, cfg: cfg, logger: logger}
}

func (w *sessionWarmup) ReadyCount() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.ready)
}

func (w *sessionWarmup) clear() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.ready = nil
	w.mu.Unlock()
}

// Take removes a pre-warmed session matching workspace, if any.
func (w *sessionWarmup) Take(workspace string) (warmSession, bool) {
	return w.TakeMatching(workspace, "", "")
}

// TakeMatching removes a pre-warmed session only when workspace, model, and mode match.
func (w *sessionWarmup) TakeMatching(workspace, model, mode string) (warmSession, bool) {
	if w == nil {
		return warmSession{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for i, s := range w.ready {
		if s.workspace != workspace {
			continue
		}
		if model != "" && s.model != model {
			continue
		}
		if mode != "" && s.mode != mode {
			continue
		}
		if model != "" && mode != "" && !s.configured {
			continue
		}
		got := s
		w.ready = append(w.ready[:i], w.ready[i+1:]...)
		return got, true
	}
	return warmSession{}, false
}

// Fill creates idle sessions up to target (blocking, used at startup).
func (w *sessionWarmup) Fill(ctx context.Context, proc *ACPProcess, workspace string, profile acpsession.ProfileConfig, model string, mode acp.SessionMode) {
	if w == nil || proc == nil || w.target <= 0 {
		return
	}
	for w.ReadyCount() < w.target {
		if ctx.Err() != nil {
			return
		}
		if !w.addOne(ctx, proc, workspace, profile, model, mode) {
			time.Sleep(200 * time.Millisecond)
		}
	}
}

// Replenish asynchronously tops up the pool after a session is consumed.
func (w *sessionWarmup) Replenish(ctx context.Context, proc *ACPProcess, workspace string, profile acpsession.ProfileConfig, model string, mode acp.SessionMode) {
	if w == nil || proc == nil || w.target <= 0 {
		return
	}
	if !w.busy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer w.busy.Store(false)
		for w.ReadyCount() < w.target {
			if ctx.Err() != nil {
				return
			}
			if w.addOne(ctx, proc, workspace, profile, model, mode) {
				continue
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
}

func (w *sessionWarmup) addOne(ctx context.Context, proc *ACPProcess, workspace string, profile acpsession.ProfileConfig, model string, mode acp.SessionMode) bool {
	proc.turnMu.Lock()
	defer proc.turnMu.Unlock()

	client, err := proc.withClient(ctx)
	if err != nil {
		if w.logger != nil {
			w.logger.Debug("session warmup: client not ready", "error", err)
		}
		return false
	}
	_ = wsutil.EnsureModelSandbox(w.cfg)
	sess, err := acpsession.NewSession(ctx, client, workspace)
	if err != nil {
		if w.logger != nil {
			w.logger.Debug("session warmup: session/new failed", "error", err)
		}
		return false
	}
	modeStr := string(mode)
	acpsession.ApplyConfig(ctx, client, sess, acpsession.ConfigureOpts{
		CWD:     workspace,
		Model:   model,
		Mode:    mode,
		Profile: profile,
		Logger:  w.logger,
	})
	client.DrainInbound(acp.DefaultInboundDrain)
	entry := warmSession{
		sessionID:  sess.SessionID,
		workspace:  workspace,
		model:      model,
		mode:       modeStr,
		configured: true,
		newResult:  sess.NewResult,
	}
	w.mu.Lock()
	w.ready = append(w.ready, entry)
	w.mu.Unlock()
	if w.logger != nil {
		w.logger.Debug("session warmup: ready", "session_id", sess.SessionID, "workspace", workspace, "model", model)
	}
	return true
}
