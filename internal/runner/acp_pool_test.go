package runner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/chaojimct/cli-agent-gateway/internal/agent"
	"github.com/chaojimct/cli-agent-gateway/internal/config"
)

func TestACPProcessPoolAcquireRelease(t *testing.T) {
	cfg := config.Default()
	cfg.Cursor.ACPPoolSize = 2
	pool := NewACPProcessPool(&agent.Profile{ID: "cursor", Binary: "cursor-agent"}, &cfg.Cursor, nil)

	var wg sync.WaitGroup
	leases := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, release, err := pool.Acquire(context.Background())
			if err != nil {
				t.Errorf("acquire: %v", err)
				return
			}
			leases <- lease.slotIndex
			time.Sleep(30 * time.Millisecond)
			release()
		}()
	}
	wg.Wait()
	close(leases)
	seen := map[int]bool{}
	for idx := range leases {
		seen[idx] = true
	}
	if len(seen) != 2 {
		t.Fatalf("expected 2 distinct slots, got %v", seen)
	}
}

func TestACPProcessPoolAcquireSlotSticky(t *testing.T) {
	cfg := config.Default()
	cfg.Cursor.ACPPoolSize = 2
	pool := NewACPProcessPool(&agent.Profile{ID: "cursor"}, &cfg.Cursor, nil)

	lease, release, err := pool.AcquireSlot(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if lease.slotIndex != 1 {
		t.Fatalf("slot=%d want 1", lease.slotIndex)
	}
	release()
}

func TestSessionWarmupTakeAndReplenishTarget(t *testing.T) {
	cfg := config.Default()
	cfg.Cursor.SessionWarmup = 2
	w := newSessionWarmup(&cfg.Cursor, nil)
	w.mu.Lock()
	w.ready = []warmSession{
		{sessionID: "s1", workspace: "/ws", model: "composer-2.5[fast=true]", mode: "ask", configured: true},
		{sessionID: "s2", workspace: "/ws", model: "default[]", mode: "ask", configured: true},
	}
	w.mu.Unlock()

	id, ok := w.Take("/ws")
	if !ok || id.sessionID != "s1" {
		t.Fatalf("take got (%+v, %v)", id, ok)
	}
	if w.ReadyCount() != 1 {
		t.Fatalf("ready=%d want 1", w.ReadyCount())
	}
}

func TestSessionWarmupTakeMatchingModel(t *testing.T) {
	cfg := config.Default()
	w := newSessionWarmup(&cfg.Cursor, nil)
	w.mu.Lock()
	w.ready = []warmSession{
		{sessionID: "slow", workspace: "/ws", model: "default[]", mode: "ask", configured: true},
		{sessionID: "fast", workspace: "/ws", model: "composer-2.5[fast=true]", mode: "ask", configured: true},
	}
	w.mu.Unlock()

	got, ok := w.TakeMatching("/ws", "composer-2.5[fast=true]", "ask")
	if !ok || got.sessionID != "fast" {
		t.Fatalf("TakeMatching got (%+v, %v)", got, ok)
	}
	if w.ReadyCount() != 1 {
		t.Fatalf("ready=%d want 1", w.ReadyCount())
	}
}
