package runner

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/chaojimct/cli-agent-gateway/internal/agent"
	"github.com/chaojimct/cli-agent-gateway/internal/acp"
	"github.com/chaojimct/cli-agent-gateway/internal/acpsession"
	"github.com/chaojimct/cli-agent-gateway/internal/config"
	"github.com/chaojimct/cli-agent-gateway/internal/workspace"
)

type acpPoolSlot struct {
	proc        *ACPProcess
	warmup      *sessionWarmup
	busy        bool
	idleSession string // stateless fast-path: reuse last session on this slot
	idleModel   string
	idleMode    string
}

func (s *acpPoolSlot) clearIdle() {
	if s == nil {
		return
	}
	s.idleSession = ""
	s.idleModel = ""
	s.idleMode = ""
}

// ACPProcessPool manages multiple long-lived ACP children per agent profile.
type ACPProcessPool struct {
	mu      sync.Mutex
	slots   []*acpPoolSlot
	profile *agent.Profile
	cfg     *config.CursorConfig
	logger  *slog.Logger
	closed  bool
}

// NewACPProcessPool creates a pool of ACP processes for one agent profile.
func NewACPProcessPool(profile *agent.Profile, cfg *config.CursorConfig, logger *slog.Logger) *ACPProcessPool {
	size := 1
	if cfg != nil && cfg.ACPPoolSize > 0 {
		size = cfg.ACPPoolSize
	}
	cp := profile
	if profile != nil {
		p := *profile
		cp = &p
	}
	slots := make([]*acpPoolSlot, size)
	for i := range slots {
		slots[i] = &acpPoolSlot{
			proc: &ACPProcess{
				Profile: cp,
				Cfg:     cfg,
				Logger:  logger,
			},
			warmup: newSessionWarmup(cfg, logger),
		}
	}
	return &ACPProcessPool{
		slots:   slots,
		profile: cp,
		cfg:     cfg,
		logger:  logger,
	}
}

// Size returns configured pool capacity.
func (p *ACPProcessPool) Size() int {
	if p == nil {
		return 0
	}
	return len(p.slots)
}

// WarmupReady returns how many idle pre-created sessions exist across all slots.
func (p *ACPProcessPool) WarmupReady() int {
	if p == nil {
		return 0
	}
	n := 0
	for _, s := range p.slots {
		if s.warmup != nil {
			n += s.warmup.ReadyCount()
		}
	}
	return n
}

// BusyCount returns slots currently serving a turn.
func (p *ACPProcessPool) BusyCount() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, s := range p.slots {
		if s.busy {
			n++
		}
	}
	return n
}

// Warmup bootstraps all pool processes and pre-creates idle sessions.
func (p *ACPProcessPool) Warmup(ctx context.Context) {
	if p == nil {
		return
	}
	ws := workspace.ForSession(p.cfg, "", false)
	model := ""
	mode := acp.ModeAsk
	profile := acpsession.ProfileConfig{}
	if p.profile != nil && p.cfg != nil {
		_, bare := agent.ParseModel(p.cfg.DefaultModel, p.profile.ID)
		model = p.profile.ResolveAgentModel(bare)
		profile = agent.ACPSessionProfile(p.profile)
	}
	for _, slot := range p.slots {
		if err := slot.proc.ensureClient(ctx); err != nil {
			if p.logger != nil {
				p.logger.Warn("acp pool warmup: process bootstrap failed",
					"agent", agentID(p.profile),
					"error", err,
				)
			}
			continue
		}
		if slot.warmup != nil {
			slot.warmup.Fill(ctx, slot.proc, ws, profile, model, mode)
		}
	}
	if p.logger != nil {
		p.logger.Info("acp pool warmed",
			"agent", agentID(p.profile),
			"pool_size", len(p.slots),
			"sessions_ready", p.WarmupReady(),
		)
	}
}

type poolLease struct {
	proc      *ACPProcess
	warmup    *sessionWarmup
	slotIndex int
	slot      *acpPoolSlot
}

// Acquire reserves an idle ACP process slot for one turn.
func (p *ACPProcessPool) Acquire(ctx context.Context) (poolLease, func(), error) {
	return p.acquire(ctx, -1)
}

// AcquireSlot reserves a specific slot (for sticky conversation routing).
func (p *ACPProcessPool) AcquireSlot(ctx context.Context, slotIndex int) (poolLease, func(), error) {
	return p.acquire(ctx, slotIndex)
}

func (p *ACPProcessPool) acquire(ctx context.Context, wantSlot int) (poolLease, func(), error) {
	if p == nil {
		return poolLease{}, nil, fmt.Errorf("acp pool not initialized")
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		p.mu.Lock()
		if p.closed {
			p.mu.Unlock()
			return poolLease{}, nil, fmt.Errorf("acp pool closed")
		}
		tryOrder := make([]int, 0, len(p.slots))
		if wantSlot >= 0 && wantSlot < len(p.slots) {
			tryOrder = append(tryOrder, wantSlot)
		}
		for i := range p.slots {
			if i != wantSlot {
				tryOrder = append(tryOrder, i)
			}
		}
		for _, i := range tryOrder {
			slot := p.slots[i]
			if !slot.busy {
				slot.busy = true
				lease := poolLease{proc: slot.proc, warmup: slot.warmup, slotIndex: i, slot: slot}
				p.mu.Unlock()
				if err := slot.proc.ensureClient(ctx); err != nil {
					p.mu.Lock()
					slot.busy = false
					p.mu.Unlock()
					if wantSlot >= 0 && i == wantSlot {
						return poolLease{}, nil, fmt.Errorf("acp slot %d unavailable: %w", wantSlot, err)
					}
					if p.logger != nil {
						p.logger.Warn("acp pool: ensure client failed", "slot", i, "error", err)
					}
					continue
				}
				release := func() {
					p.mu.Lock()
					slot.busy = false
					p.mu.Unlock()
				}
				return lease, release, nil
			}
		}
		p.mu.Unlock()

		if ctx.Err() != nil {
			return poolLease{}, nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			if wantSlot >= 0 {
				return poolLease{}, nil, fmt.Errorf("acp slot %d busy", wantSlot)
			}
			return poolLease{}, nil, fmt.Errorf("acp pool busy: all %d slots in use", len(p.slots))
		}
		select {
		case <-ctx.Done():
			return poolLease{}, nil, ctx.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}
}

// Invalidate shuts down all processes in the pool.
func (p *ACPProcessPool) Invalidate() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.closed = false // allow reuse after config rebuild replaces pool
	slots := p.slots
	p.mu.Unlock()
	for _, s := range slots {
		s.proc.invalidate()
		s.clearIdle()
		if s.warmup != nil {
			s.warmup.clear()
		}
	}
}

// Close shuts down the pool permanently.
func (p *ACPProcessPool) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.closed = true
	slots := p.slots
	p.mu.Unlock()
	for _, s := range slots {
		s.proc.invalidate()
		s.clearIdle()
		if s.warmup != nil {
			s.warmup.clear()
		}
	}
}

// Restarts returns cumulative process restart count across all slots.
func (p *ACPProcessPool) Restarts() uint32 {
	if p == nil {
		return 0
	}
	var n uint32
	for _, s := range p.slots {
		n += s.proc.Restarts()
	}
	return n
}

func agentID(p *agent.Profile) string {
	if p == nil {
		return "unknown"
	}
	return p.ID
}
