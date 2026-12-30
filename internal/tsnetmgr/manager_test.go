package tsnetmgr

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type mockRuntime struct {
	slug    string
	mode    string
	started chan struct{}
	mu      sync.Mutex
	closed  bool
}

func (m *mockRuntime) Run(ctx context.Context, onStatus StatusCallback) error {
	close(m.started)
	switch m.mode {
	case "fail":
		return errors.New("boom")
	case "panic":
		panic("unexpected crash")
	case "needs_login":
		onStatus(Status{State: StateNeedsLogin, LoginURL: "https://login.tailscale.com/a/1234"})
		<-ctx.Done()
		return nil
	default:
		onStatus(Status{State: StateRunning, IPs: []string{"100.64.0.42"}})
		<-ctx.Done()
		return nil
	}
}

func (m *mockRuntime) Close() error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	return nil
}

type mockFactory struct {
	modes    map[string]string
	runtimes map[string]*mockRuntime
	mu       sync.Mutex
}

func (f *mockFactory) NewRuntime(nsSlug string) (Runtime, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	mode := f.modes[nsSlug]
	if mode == "init_err" {
		return nil, errors.New("factory refused")
	}
	rt := &mockRuntime{slug: nsSlug, mode: mode, started: make(chan struct{})}
	f.runtimes[nsSlug] = rt
	return rt, nil
}

func waitForState(t *testing.T, reg *Registry, nsSlug string, want State) Status {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st := reg.Status(nsSlug)
		if st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("namespace %q stayed in state %q, want %q", nsSlug, reg.Status(nsSlug).State, want)
	return Status{}
}

func TestRegistryIsolatesSiblingLifecycles(t *testing.T) {
	factory := &mockFactory{
		modes: map[string]string{
			"alpha": "run",
			"beta":  "needs_login",
			"gamma": "fail",
			"delta": "panic",
			"eps":   "init_err",
		},
		runtimes: make(map[string]*mockRuntime),
	}
	reg := NewRegistry(factory)
	ctx := context.Background()

	if err := reg.StartNamespace(ctx, "alpha"); err != nil {
		t.Fatalf("start alpha: %v", err)
	}
	if err := reg.StartNamespace(ctx, "beta"); err != nil {
		t.Fatalf("start beta: %v", err)
	}
	if err := reg.StartNamespace(ctx, "gamma"); err != nil {
		t.Fatalf("start gamma: %v", err)
	}
	if err := reg.StartNamespace(ctx, "delta"); err != nil {
		t.Fatalf("start delta: %v", err)
	}
	if err := reg.StartNamespace(ctx, "eps"); err == nil {
		t.Fatal("expected init_err for eps")
	}

	waitForState(t, reg, "alpha", StateRunning)
	betaSt := waitForState(t, reg, "beta", StateNeedsLogin)
	if betaSt.LoginURL != "https://login.tailscale.com/a/1234" {
		t.Fatalf("beta login url = %q", betaSt.LoginURL)
	}
	waitForState(t, reg, "gamma", StateError)
	waitForState(t, reg, "delta", StateError)
	waitForState(t, reg, "eps", StateError)

	// Stopping beta must not disturb alpha.
	if err := reg.StopNamespace("beta"); err != nil {
		t.Fatalf("stop beta: %v", err)
	}
	waitForState(t, reg, "beta", StateStopped)
	if got := reg.Status("alpha").State; got != StateRunning {
		t.Fatalf("alpha disturbed after stopping beta: %q", got)
	}

	if err := reg.CloseAll(); err != nil {
		t.Fatalf("CloseAll: %v", err)
	}
	waitForState(t, reg, "alpha", StateStopped)
}

func TestExtractAuthURL(t *testing.T) {
	got := ExtractAuthURL("To authenticate, visit: https://login.tailscale.com/a/deadbeef1234.")
	if got != "https://login.tailscale.com/a/deadbeef1234" {
		t.Fatalf("ExtractAuthURL = %q", got)
	}
	if got := ExtractAuthURL("listening on http://127.0.0.1:8080"); got != "" {
		t.Fatalf("unexpected url: %q", got)
	}
}
