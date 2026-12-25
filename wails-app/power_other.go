//go:build !windows

package main

// Keep-awake / sleep is Windows-only (the shipped app targets Windows
// 11); other platforms compile against these no-ops so the engine and
// UI logic stay portable and testable.

type powerGuard struct{}

// acquirePowerGuard is a no-op off Windows.
func acquirePowerGuard() (*powerGuard, error) { return &powerGuard{}, nil }

// Release is a no-op off Windows.
func (g *powerGuard) Release() {}

// suspendSystem is a no-op off Windows.
func suspendSystem() error { return nil }
