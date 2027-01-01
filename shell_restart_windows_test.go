package main

import (
	"testing"
	"time"
)

func TestShellRestartLimit(t *testing.T) {
	var policy shellRestartPolicy
	start := time.Now()
	for _, tc := range []struct {
		second int
		want   bool
	}{
		{0, true}, {15, true}, {59, false}, {60, true}, {61, false}, {75, true},
	} {
		if policy.allow(start.Add(time.Duration(tc.second)*time.Second)) != tc.want {
			t.Fatalf("unexpected restart decision at t=%ds", tc.second)
		}
	}
}

func TestShellRestartOwnership(t *testing.T) {
	old, stopped, pending, policy := activeProc, shellStopped, shellPending, shellRecovery
	defer func() {
		shellLaunchMu.Lock()
		defer shellLaunchMu.Unlock()
		activeProc, shellStopped, shellPending, shellRecovery = old, stopped, pending, policy
	}()
	shellStopped = false
	shellPending = nil
	shellRecovery = shellRestartPolicy{}
	p := &shellProcess{done: make(chan struct{})}
	activeProc = p
	shellExited(&shellProcess{done: make(chan struct{})}, 0xc0000005)
	if activeProc != p || shellPending != nil {
		t.Fatal("stale process affected live shell")
	}
	shellExited(p, 0)
	if activeProc != nil || shellPending != nil {
		t.Fatal("normal exit scheduled restart")
	}
	p = &shellProcess{done: make(chan struct{})}
	activeProc = p
	shellExited(p, 0xc0000005)
	if activeProc != nil || shellPending != p {
		t.Fatal("crash did not schedule restart")
	}
	closeShellWindow()
	restartShell(p)
	if !shellStopped || activeProc != nil || shellPending != nil {
		t.Fatal("shutdown did not cancel restart")
	}
}
