package controlplane

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/canter0/canter/internal/wrencomputer"
	"github.com/canter0/canter/sdk"
	"github.com/jackc/pgx/v5/pgxpool"
)

type burstTestEngine struct {
	*sandboxFakeEngine
	starts, deletes chan string
	plans           chan struct{}
	releasePlan     chan struct{}
}

func (e *burstTestEngine) PlanVPS(ctx context.Context, workspace, id string, r sdk.VPSRequest) (sdk.VPSPlan, error) {
	if e.plans != nil {
		e.plans <- struct{}{}
		select {
		case <-ctx.Done():
			return sdk.VPSPlan{}, ctx.Err()
		case <-e.releasePlan:
		}
	}
	return e.sandboxFakeEngine.PlanVPS(ctx, workspace, id, r)
}
func (e *burstTestEngine) ApplyVPS(ctx context.Context, plan sdk.VPSPlan) (sdk.State, error) {
	e.starts <- plan.Spec.Metadata.Name
	<-ctx.Done()
	return sdk.State{}, ctx.Err()
}
func (e *burstTestEngine) DestroyVPS(ctx context.Context, plan sdk.VPSPlan) (sdk.State, error) {
	e.deletes <- plan.Spec.Metadata.Name
	<-ctx.Done()
	return sdk.State{}, ctx.Err()
}

func TestSandboxDispatchBurst(t *testing.T) {
	f := sandboxFixture(t)
	f.enable(t)
	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	cfg := f.s.pool.Config()
	cfg.MaxConns = 2
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	f.h.service.Store = NewStore(pool)
	f.h.config.Sandboxes.FreeMax = 8
	e := &burstTestEngine{sandboxFakeEngine: f.engine, starts: make(chan string, 16), deletes: make(chan string, 16)}
	f.h.service.Engine = e
	for i := range 2 {
		v := f.create(t, fmt.Sprintf("old-%d", i), "free-1x1", 202)
		if err := f.h.RequestSandboxDelete(ctx, f.space.ID, v.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID}); err != nil {
			t.Fatal(err)
		}
	}
	first := f.create(t, "first", "free-1x1", 202)
	done := make(chan error, 1)
	d := &SandboxDispatcher{Server: f.h}
	go func() { done <- d.runSandboxWork(ctx) }()
	defer func() {
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("dispatcher stopped: %v", err)
		}
	}()
	next := func(ch chan string) string {
		t.Helper()
		select {
		case id := <-ch:
			return id
		case <-time.After(3 * time.Second):
			t.Fatal("work starved while other provider calls held open")
			return ""
		}
	}
	if next(e.deletes) == next(e.deletes) || next(e.starts) != first.ID {
		t.Fatal("incorrect dispatch")
	}
	// Force the in-flight row to be first on the next scan while its
	// advisory lock remains held. New work must still enter immediately.
	if _, err := f.s.pool.Exec(ctx, `UPDATE sandboxes SET next_attempt_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	pending := map[string]bool{}
	for i := range 4 {
		pending[f.create(t, fmt.Sprintf("new-%d", i), "free-1x1", 202).ID] = true
	}
	for range 4 {
		id := next(e.starts)
		if !pending[id] {
			t.Fatal("duplicate or unknown dispatch")
		}
		delete(pending, id)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	f.create(t, "waiting", "free-1x1", 202)
	select {
	case <-e.starts:
		t.Fatal("exceeded burst bound")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestSandboxDispatchConcurrentPlanning(t *testing.T) {
	f := sandboxFixture(t)
	f.enable(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	e := &burstTestEngine{sandboxFakeEngine: f.engine, plans: make(chan struct{}, 6), releasePlan: make(chan struct{})}
	f.h.service.Engine = e
	results := make(chan error, 6)
	for i := range 6 {
		go func() {
			_, err := f.h.CreateSandbox(ctx, f.space.ID, f.account.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID}, SandboxCreateInput{Name: fmt.Sprintf("planned-%d", i), Size: "free-1x1"})
			results <- err
		}()
	}
	for range 6 {
		select {
		case <-e.plans:
		case <-ctx.Done():
			t.Fatal("catalog reads serialized behind workspace lock")
		}
	}
	close(e.releasePlan)
	admitted, denied := 0, 0
	for range 6 {
		switch err := <-results; {
		case err == nil:
			admitted++
		case errors.Is(err, ErrCapacity):
			denied++
		default:
			t.Error(err)
		}
	}
	if admitted != 5 || denied != 1 {
		t.Fatalf("admitted %d denied %d", admitted, denied)
	}
}

type waitingProbe struct {
	*sandboxFakeClient
	entered chan struct{}
}

func (p *waitingProbe) Probe(ctx context.Context) (wrencomputer.Capabilities, error) {
	close(p.entered)
	<-ctx.Done()
	return wrencomputer.Capabilities{}, ctx.Err()
}

func TestSandboxDispatchDeleteDuringProbe(t *testing.T) {
	f := sandboxFixture(t)
	f.enable(t)
	v := f.create(t, "waiting-for-tools", "free-1x1", 202)
	entered := make(chan struct{})
	f.h.sandboxDial = func(wrencomputer.Config) (sandboxAgentClient, error) {
		return &waitingProbe{&sandboxFakeClient{}, entered}, nil
	}
	d := &SandboxDispatcher{Server: f.h}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan error, 1)
	go func() { done <- d.runSandboxWork(ctx) }()
	defer func() { stop(); <-done }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("guest probe never started")
	}
	if err := f.h.RequestSandboxDelete(ctx, f.space.ID, v.ID, sdk.ActorRef{Kind: "human", ID: f.account.ID}); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	for {
		box, err := f.s.Sandbox(ctx, f.space.ID, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		if box.Phase == "deleted" {
			return
		}
		if box.Phase != "deleting" {
			t.Fatalf("unexpected phase after delete: %s", box.Phase)
		}
		select {
		case <-deadline:
			t.Fatal("probe still blocks deletion")
		case <-time.After(10 * time.Millisecond):
		}
	}
}
